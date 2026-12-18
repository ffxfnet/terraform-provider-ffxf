package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestLoadBalancerCreateBilling(t *testing.T) {
	for _, tc := range []struct {
		name, requested, coupon, billing string
		warning                          bool
	}{
		{"default", "", "", `{"mode":"hourly","rate":"0.010","currency":"CAD"}`, false},
		{"hourly", "hourly", "", `{"mode":"hourly","rate":"0.010","price":null,"currency":"CAD","renews_at":null,"pending_invoice":null}`, false},
		{"pending", "monthly", "PROMO", `{"mode":"hourly","rate":"0.010","price":null,"currency":"CAD","renews_at":null,"pending_invoice":{"id":7,"mode":"monthly","url":"https://panel/invoice/7"}}`, false},
		{"paid", "yearly", "PROMO", `{"mode":"yearly","rate":null,"price":"73.00","currency":"CAD","renews_at":"2027-01-01T00:00:00Z","pending_invoice":null}`, false},
		{"order failed", "monthly", "PROMO", `{"mode":"hourly","rate":"0.010","currency":"CAD"}`, true},
		{"null", "monthly", "PROMO", `null`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if (tc.requested == "" && body["billing"] != nil) || (tc.requested != "" && body["billing"] != tc.requested) || (tc.coupon == "" && body["coupon"] != nil) || (tc.coupon != "" && body["coupon"] != tc.coupon) || r.Header.Get("Idempotency-Key") == "" {
					t.Errorf("request = %#v", body)
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"data":{"id":8,"name":"edge","vpc":12,"billing":` + tc.billing + `}}`))
			}))
			defer server.Close()
			ctx := context.Background()
			r := &LoadBalancerResource{client: testAPIClient(server)}
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			plan := tfsdk.Plan{Schema: schema.Schema}
			model := LoadBalancerResourceModel{
				Name: types.StringValue("edge"), VPC: types.Int64Value(12), BillingMode: types.StringNull(), Coupon: types.StringNull(),
				Certificates: types.ListUnknown(types.ObjectType{AttrTypes: map[string]attr.Type{"hostname": types.StringType, "status": types.StringType, "expires_at": types.StringType, "error": types.StringType}}),
				Billing:      types.ObjectUnknown(loadBalancerBillingTypes()),
			}
			if tc.requested != "" {
				model.BillingMode = types.StringValue(tc.requested)
			}
			if tc.coupon != "" {
				model.Coupon = types.StringValue(tc.coupon)
			}
			if diags := plan.Set(ctx, &model); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.CreateResponse{State: tfsdk.State{Schema: schema.Schema}}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
			if resp.Diagnostics.HasError() || (len(resp.Diagnostics) > 0) != tc.warning {
				t.Fatalf("diagnostics: %v", resp.Diagnostics)
			}
			if diags := resp.State.Get(ctx, &model); diags.HasError() {
				t.Fatal(diags)
			}
			wantMode := tc.requested
			if wantMode == "" || tc.name == "order failed" {
				wantMode = "hourly"
			}
			if model.ID.ValueInt64() != 8 || model.BillingMode.ValueString() != wantMode {
				t.Fatalf("state = %#v", model)
			}
			if tc.name == "null" {
				if !model.Billing.IsNull() {
					t.Fatal("billing should be null")
				}
				return
			}
			attrs := model.Billing.Attributes()
			if tc.name == "pending" {
				invoice := attrs["pending_invoice"].(types.Object)
				if invoice.Attributes()["id"].(types.Int64).ValueInt64() != 7 || !attrs["price"].IsNull() {
					t.Fatalf("billing = %#v", attrs)
				}
			}
			if tc.name == "paid" && (!attrs["rate"].IsNull() || attrs["price"].(types.String).ValueString() != "73.00") {
				t.Fatalf("billing = %#v", attrs)
			}
		})
	}
}

func TestLoadBalancerUpdateChangesBillingWithoutReplacement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /load-balancers/8/billing":
			if r.Header.Get("Idempotency-Key") == "" {
				t.Error("billing request missing idempotency key")
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode billing request: %v", err)
			}
			if body["billing"] != "yearly" || body["coupon"] != "PROMO" {
				t.Errorf("billing request = %#v", body)
			}
			_, _ = w.Write([]byte(`{"data":{"billing":"yearly","paid":false,"invoice":{"id":12,"url":"https://panel/invoice/12"}}}`))
		case "GET /load-balancers/8":
			_, _ = w.Write([]byte(`{"data":{"id":8,"name":"edge","status":"active","vpc":12,"config_applied":true,"pools":[],"listeners":[],"certificates":[],"billing":{"mode":"hourly","rate":"0.010","currency":"CAD","pending_invoice":{"id":12,"mode":"yearly","url":"https://panel/invoice/12"}},"created_at":"2026-10-06T12:00:00Z"}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	r := &LoadBalancerResource{client: testAPIClient(server)}
	var schemaResponse resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	stateModel := LoadBalancerResourceModel{
		ID: types.Int64Value(8), Name: types.StringValue("edge"), VPC: types.Int64Value(12),
		BillingMode: types.StringValue("hourly"), Coupon: types.StringNull(), BillingCoupon: types.StringNull(),
		Certificates: types.ListNull(types.ObjectType{AttrTypes: map[string]attr.Type{
			"hostname": types.StringType, "status": types.StringType, "expires_at": types.StringType, "error": types.StringType,
		}}),
		Billing: types.ObjectNull(loadBalancerBillingTypes()),
	}
	planModel := stateModel
	planModel.BillingMode = types.StringValue("yearly")
	planModel.BillingCoupon = types.StringValue("PROMO")
	state := tfsdk.State{Schema: schemaResponse.Schema}
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := state.Set(ctx, &stateModel); diags.HasError() {
		t.Fatal(diags)
	}
	if diags := plan.Set(ctx, &planModel); diags.HasError() {
		t.Fatal(diags)
	}
	response := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{State: state, Plan: plan}, &response)
	if response.Diagnostics.HasError() || len(response.Diagnostics) != 1 {
		t.Fatalf("Update() diagnostics = %v, want one invoice warning", response.Diagnostics)
	}
	var got LoadBalancerResourceModel
	response.Diagnostics.Append(response.State.Get(ctx, &got)...)
	if response.Diagnostics.HasError() || got.BillingMode.ValueString() != "yearly" {
		t.Fatalf("updated billing state = %#v, diagnostics = %v", got.BillingMode, response.Diagnostics)
	}
	billingMode := schemaResponse.Schema.Attributes["billing_mode"].(schema.StringAttribute)
	if len(billingMode.PlanModifiers) != 0 {
		t.Fatal("billing changes must not require replacement")
	}
}

func TestLoadBalancerPoolSourceHTTPSInput(t *testing.T) {
	input := poolInputMap(LoadBalancerPoolResourceModel{Name: types.StringValue("backend"), Protocol: types.StringValue("tcp"), Algorithm: types.StringValue("source"), HealthType: types.StringValue("https"), HealthPath: types.StringValue("/health")})
	if input["algorithm"] != "source" || input["health_type"] != "https" || input["protocol"] != "tcp" {
		t.Fatalf("pool input = %#v", input)
	}
}

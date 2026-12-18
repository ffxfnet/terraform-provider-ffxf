package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceSchema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
)

func TestInstanceReadRefreshesState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/vms/42" {
			t.Errorf("request = %s %s, want GET /vms/42", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"id":42,"hostname":"web-01","status":"running","plan":"nano","region":"montreal","image":"debian-13","ipv4":null,"billing":{"mode":"hourly","pending_invoice":{"id":7,"mode":"monthly","url":"https://panel/invoice/7"}}}}`))
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	state := newInstanceState(t, InstanceResourceModel{
		ID:       types.Int64Value(42),
		Hostname: types.StringValue("stale-hostname"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringValue("192.0.2.4"),
	})
	response := resource.ReadResponse{State: state}

	instance.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("Read() diagnostics = %v", response.Diagnostics)
	}

	var got InstanceResourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &got)...)
	if response.Diagnostics.HasError() {
		t.Fatalf("read refreshed state: %v", response.Diagnostics)
	}
	if got.Hostname.ValueString() != "web-01" {
		t.Errorf("Read() Hostname = %q, want web-01", got.Hostname.ValueString())
	}
	if !got.IPv4.IsNull() {
		t.Errorf("Read() IPv4 = %v, want null", got.IPv4)
	}
	if got.Billing.ValueString() != "monthly" {
		t.Errorf("Read() Billing = %q, want pending monthly mode", got.Billing.ValueString())
	}
}

func TestInstanceReadRemovesMissingVMFromState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	state := newInstanceState(t, InstanceResourceModel{
		ID:       types.Int64Value(42),
		Hostname: types.StringValue("web-01"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringNull(),
	})
	response := resource.ReadResponse{State: state}

	instance.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("Read() diagnostics = %v", response.Diagnostics)
	}
	if !response.State.Raw.IsNull() {
		t.Fatal("Read() should remove the missing VM from state")
	}
}

func TestInstanceUpdateChangesHostname(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/vms/42" {
			t.Errorf("request = %s %s, want PATCH /vms/42", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"id":42,"hostname":"web-02","status":"running","plan":"nano","region":"montreal","image":"debian-13","ipv4":"192.0.2.4","billing":{"mode":"hourly"}}}`))
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	state := newInstanceState(t, InstanceResourceModel{
		ID:       types.Int64Value(42),
		Hostname: types.StringValue("web-01"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringValue("192.0.2.4"),
	})
	plan := newInstancePlan(t, InstanceResourceModel{
		ID:       types.Int64Value(42),
		Hostname: types.StringValue("web-02"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringValue("192.0.2.4"),
	})
	response := resource.UpdateResponse{State: state}

	instance.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("Update() diagnostics = %v", response.Diagnostics)
	}

	var got InstanceResourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &got)...)
	if response.Diagnostics.HasError() {
		t.Fatalf("read updated state: %v", response.Diagnostics)
	}
	if got.Hostname.ValueString() != "web-02" {
		t.Errorf("Update() Hostname = %q, want web-02", got.Hostname.ValueString())
	}

	var schemaResp resource.SchemaResponse
	instance.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	idAttr, ok := schemaResp.Schema.Attributes["id"].(resourceSchema.Int64Attribute)
	if !ok || len(idAttr.PlanModifiers) == 0 {
		t.Fatal("instance id attribute must use UseStateForUnknown plan modifier so in-place updates do not mark id unknown")
	}
	ipv4Attr, ok := schemaResp.Schema.Attributes["ipv4"].(resourceSchema.StringAttribute)
	if !ok || len(ipv4Attr.PlanModifiers) == 0 {
		t.Fatal("instance ipv4 attribute must use UseStateForUnknown plan modifier")
	}
}

func TestInstanceUpdateChangesBillingWithoutReplacement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/vms/42/billing" {
			t.Errorf("request = %s %s, want POST /vms/42/billing", r.Method, r.URL.Path)
		}
		if r.Header.Get("Idempotency-Key") == "" {
			t.Error("billing change request missing idempotency key")
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode billing request: %v", err)
		}
		if body["billing"] != "monthly" || body["coupon"] != "PROMO" {
			t.Errorf("billing request = %#v", body)
		}
		_, _ = w.Write([]byte(`{"data":{"billing":"monthly","paid":false,"invoice":{"id":12,"url":"https://panel/invoice/12"}}}`))
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	state := newInstanceState(t, InstanceResourceModel{
		ID: types.Int64Value(42), Hostname: types.StringValue("web-01"),
		Plan: types.StringValue("nano"), Region: types.StringValue("montreal"),
		Image: types.StringValue("debian-13"), Billing: types.StringValue("hourly"),
		ExtraDiskGB: types.Int64Null(), Coupon: types.StringNull(), BillingCoupon: types.StringNull(),
	})
	plan := newInstancePlan(t, InstanceResourceModel{
		ID: types.Int64Value(42), Hostname: types.StringValue("web-01"),
		Plan: types.StringValue("nano"), Region: types.StringValue("montreal"),
		Image: types.StringValue("debian-13"), Billing: types.StringValue("monthly"),
		ExtraDiskGB: types.Int64Null(), Coupon: types.StringNull(), BillingCoupon: types.StringValue("PROMO"),
	})
	response := resource.UpdateResponse{State: state}
	instance.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() || len(response.Diagnostics) != 1 {
		t.Fatalf("Update() diagnostics = %v, want one invoice warning", response.Diagnostics)
	}
	var got InstanceResourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &got)...)
	if response.Diagnostics.HasError() || got.Billing.ValueString() != "monthly" {
		t.Fatalf("updated billing state = %#v, diagnostics = %v", got.Billing, response.Diagnostics)
	}
	var schemaResponse resource.SchemaResponse
	instance.Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)
	billing := schemaResponse.Schema.Attributes["billing"].(resourceSchema.StringAttribute)
	if len(billing.PlanModifiers) != 0 {
		t.Fatal("billing changes must not require replacement")
	}
}

func TestInstanceConfigureSetsClient(t *testing.T) {
	instance := &InstanceResource{}
	apiClient := client.NewClient("https://example.test/v1", "token")
	instance.Configure(context.Background(), resource.ConfigureRequest{ProviderData: apiClient}, &resource.ConfigureResponse{})
	if instance.client != apiClient {
		t.Fatal("Configure() did not set the API client")
	}
	instance.Configure(context.Background(), resource.ConfigureRequest{}, &resource.ConfigureResponse{})
}

func TestInstanceCreateSetsStateWithoutAction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/vms" {
			t.Errorf("request = %s %s, want POST /vms", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Idempotency-Key"); got == "" {
			t.Error("Create() should send an idempotency key")
		}
		var request client.CreateVmRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode Create() request: %v", err)
		} else if request.Billing != "hourly" || request.Coupon != "PROMO" {
			t.Errorf("Create() billing and coupon = %q, %q, want hourly default and PROMO", request.Billing, request.Coupon)
		}
		_, _ = w.Write([]byte(`{"data":{"vm":{"id":42,"hostname":"web-01","status":"pending_payment","ipv4":"192.0.2.4"},"action":{"id":0}}}`))
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		ID:       types.Int64Null(),
		Hostname: types.StringValue("web-01"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringNull(),
		Coupon:   types.StringValue("PROMO"),
		IPv4:     types.StringUnknown(),
	})
	state := newInstanceState(t, InstanceResourceModel{
		ID:       types.Int64Null(),
		Hostname: types.StringNull(),
		Plan:     types.StringNull(),
		Region:   types.StringNull(),
		Image:    types.StringNull(),
		Billing:  types.StringNull(),
		IPv4:     types.StringNull(),
	})
	response := resource.CreateResponse{State: state}

	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("Create() diagnostics = %v", response.Diagnostics)
	}
	var got InstanceResourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &got)...)
	if response.Diagnostics.HasError() {
		t.Fatalf("read created state: %v", response.Diagnostics)
	}
	if got.ID.ValueInt64() != 42 || got.IPv4.ValueString() != "192.0.2.4" {
		t.Errorf("Create() state = %#v, want VM 42 and assigned IPv4", got)
	}
}

func TestInstanceCreateRefreshesVMAfterActionCompletes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/vms":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"data":{"vm":{"id":42,"hostname":"web-01","status":"creating","ipv4":null,"specs":{"disk_gb":10,"extra_disk_gb":0,"disk_resize":null}},"action":{"id":99,"status":"pending"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/actions/99":
			_, _ = w.Write([]byte(`{"data":{"id":99,"status":"completed"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/vms/42":
			_, _ = w.Write([]byte(`{"data":{"id":42,"hostname":"web-01","status":"running","plan":"nano","region":"montreal","image":"debian-13","ipv4":"23.159.52.60","billing":{"mode":"hourly"},"specs":{"disk_gb":10,"extra_disk_gb":0,"disk_resize":null}}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		ID:       types.Int64Null(),
		Hostname: types.StringValue("web-01"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringUnknown(),
	})
	response := resource.CreateResponse{State: newInstanceState(t, InstanceResourceModel{})}

	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("Create() diagnostics = %v", response.Diagnostics)
	}
	var got InstanceResourceModel
	response.Diagnostics.Append(response.State.Get(context.Background(), &got)...)
	if response.Diagnostics.HasError() {
		t.Fatalf("read created state: %v", response.Diagnostics)
	}
	if got.ID.ValueInt64() != 42 || got.IPv4.ValueString() != "23.159.52.60" {
		t.Fatalf("Create() state = %#v, want VM 42 with refreshed IPv4 23.159.52.60", got)
	}
}

func TestInstanceCreateReportsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		ID:       types.Int64Null(),
		Hostname: types.StringValue("web-01"),
		Plan:     types.StringValue("nano"),
		Region:   types.StringValue("montreal"),
		Image:    types.StringValue("debian-13"),
		Billing:  types.StringValue("hourly"),
		IPv4:     types.StringUnknown(),
	})
	response := resource.CreateResponse{State: newInstanceState(t, InstanceResourceModel{
		ID: types.Int64Null(), Hostname: types.StringNull(), Plan: types.StringNull(),
		Region: types.StringNull(), Image: types.StringNull(), Billing: types.StringNull(), IPv4: types.StringNull(),
	})}

	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if !response.Diagnostics.HasError() {
		t.Fatal("Create() should report an API error")
	}
}

func TestInstanceCreateSendsPrivateNetworkAndDisk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input client.CreateVmRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("decode VM request: %v", err)
			return
		}
		if input.VPC == nil || *input.VPC != 12 || input.VPCIP == nil || *input.VPCIP != "10.0.0.15" || input.ExtraDiskGB == nil || *input.ExtraDiskGB != 20 {
			t.Errorf("unexpected VM request: %+v", input)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"data":{"vm":{"id":42,"ipv4":null,"specs":{"disk_gb":40,"extra_disk_gb":20,"disk_resize":null}},"action":null}}`))
	}))
	defer server.Close()
	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		Hostname: types.StringValue("web"), Plan: types.StringValue("nano"), Region: types.StringValue("montreal"),
		Image: types.StringValue("debian"), VPC: types.Int64Value(12), VPCIP: types.StringValue("10.0.0.15"),
		ExtraDiskGB: types.Int64Value(20), IPv4: types.StringUnknown(),
	})
	response := resource.CreateResponse{State: newInstanceState(t, InstanceResourceModel{})}
	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	var result InstanceResourceModel
	if diags := response.State.Get(context.Background(), &result); diags.HasError() {
		t.Fatal(diags)
	}
	if !result.IPv4.IsNull() || result.DiskGB.ValueInt64() != 40 || !result.DiskResize.IsNull() {
		t.Fatalf("unexpected state: %+v", result)
	}
}

func TestInstanceCreateReportsPendingPayment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"data":{"vm":{"id":42,"ipv4":null},"action":null,"invoice":{"id":91,"url":"https://example.test/invoice"}}}`))
	}))
	defer server.Close()
	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		Hostname: types.StringValue("web"), Plan: types.StringValue("nano"), Region: types.StringValue("montreal"),
		Image: types.StringValue("debian"), Billing: types.StringValue("monthly"),
	})
	response := resource.CreateResponse{State: newInstanceState(t, InstanceResourceModel{})}
	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() || len(response.Diagnostics.Warnings()) != 1 {
		t.Fatalf("expected a pending payment warning: %v", response.Diagnostics)
	}
	var result InstanceResourceModel
	if diags := response.State.Get(context.Background(), &result); diags.HasError() || result.ID.ValueInt64() != 42 {
		t.Fatalf("pending VM must remain in state: %+v, %v", result, diags)
	}
}

func TestInstanceCreateRejectsPrivateIPWithoutVPC(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	defer server.Close()
	instance := &InstanceResource{client: testAPIClient(server)}
	plan := newInstancePlan(t, InstanceResourceModel{
		Hostname: types.StringValue("web"), Plan: types.StringValue("nano"), Region: types.StringValue("montreal"),
		Image: types.StringValue("debian"), VPCIP: types.StringValue("10.0.0.15"),
	})
	response := resource.CreateResponse{State: newInstanceState(t, InstanceResourceModel{})}
	instance.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if !response.Diagnostics.HasError() || called {
		t.Fatalf("expected validation error before API call, got %v; called = %t", response.Diagnostics, called)
	}
}

func TestInstanceReadRefreshesDiskDrift(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"id":42,"hostname":"web","plan":"nano","region":"montreal","image":"debian","specs":{"disk_gb":50,"extra_disk_gb":30,"disk_resize":"restart_to_use"}}}`))
	}))
	defer server.Close()
	instance := &InstanceResource{client: testAPIClient(server)}
	state := newInstanceState(t, InstanceResourceModel{
		ID: types.Int64Value(42), Hostname: types.StringValue("web"), Plan: types.StringValue("nano"),
		Region: types.StringValue("montreal"), Image: types.StringValue("debian"),
		ExtraDiskGB: types.Int64Value(20), DiskGB: types.Int64Value(40), DiskResize: types.StringNull(),
	})
	response := resource.ReadResponse{State: state}
	instance.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	var result InstanceResourceModel
	if diags := response.State.Get(context.Background(), &result); diags.HasError() {
		t.Fatal(diags)
	}
	if result.ExtraDiskGB.ValueInt64() != 30 || result.DiskGB.ValueInt64() != 50 || result.DiskResize.ValueString() != "restart_to_use" {
		t.Fatalf("unexpected refreshed disk state: %+v", result)
	}
}

func TestInstanceAddingExistingDiskOptionDoesNotOrderAgain(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != "/vms/42" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":{"id":42,"specs":{"disk_gb":50,"extra_disk_gb":30}}}`))
	}))
	defer server.Close()
	instance := &InstanceResource{client: testAPIClient(server)}
	model := InstanceResourceModel{
		ID: types.Int64Value(42), Hostname: types.StringValue("web"), Plan: types.StringValue("nano"),
		Region: types.StringValue("montreal"), Image: types.StringValue("debian"),
	}
	state := newInstanceState(t, model)
	model.ExtraDiskGB = types.Int64Value(30)
	plan := newInstancePlan(t, model)
	response := resource.UpdateResponse{State: state}
	instance.Update(context.Background(), resource.UpdateRequest{State: state, Plan: plan}, &response)
	if response.Diagnostics.HasError() || calls != 1 {
		t.Fatalf("diagnostics = %v; calls = %d", response.Diagnostics, calls)
	}
}

func TestInstanceDiskGrowth(t *testing.T) {
	for _, tc := range []struct {
		name        string
		target      int64
		invoice     string
		wantRequest bool
		wantError   bool
	}{
		{name: "grow", target: 30, invoice: "null", wantRequest: true},
		{name: "pending invoice", target: 30, invoice: `{"id":91,"url":"https://example.test/invoice"}`, wantRequest: true, wantError: true},
		{name: "shrink", target: 10, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.Path != "/vms/42/disk" || r.Header.Get("Idempotency-Key") == "" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var body map[string]int64
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["extra_disk_gb"] != tc.target {
					t.Errorf("disk request = %v, error %v", body, err)
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"data":{"vm":{"specs":{"disk_gb":50,"extra_disk_gb":30,"disk_resize":"resizing"}},"invoice":` + tc.invoice + `}}`))
			}))
			defer server.Close()
			instance := &InstanceResource{client: testAPIClient(server)}
			model := InstanceResourceModel{
				ID: types.Int64Value(42), Hostname: types.StringValue("web"), Plan: types.StringValue("nano"),
				Region: types.StringValue("montreal"), Image: types.StringValue("debian"),
				ExtraDiskGB: types.Int64Value(20), DiskGB: types.Int64Value(40), DiskResize: types.StringNull(),
			}
			state := newInstanceState(t, model)
			model.ExtraDiskGB = types.Int64Value(tc.target)
			plan := newInstancePlan(t, model)
			response := resource.UpdateResponse{State: state}
			instance.Update(context.Background(), resource.UpdateRequest{State: state, Plan: plan}, &response)
			if response.Diagnostics.HasError() != tc.wantError || called != tc.wantRequest {
				t.Fatalf("diagnostics = %v, called = %t", response.Diagnostics, called)
			}
			var result InstanceResourceModel
			if diags := response.State.Get(context.Background(), &result); diags.HasError() {
				t.Fatal(diags)
			}
			want := int64(20)
			if !tc.wantError {
				want = tc.target
				if result.DiskResize.ValueString() != "resizing" {
					t.Errorf("disk_resize = %v", result.DiskResize)
				}
			}
			if result.ExtraDiskGB.ValueInt64() != want {
				t.Errorf("extra_disk_gb = %v, want %d", result.ExtraDiskGB, want)
			}
		})
	}
}

func TestInstanceDeleteHandlesAPIResponses(t *testing.T) {
	for _, statusCode := range []int{http.StatusAccepted, http.StatusNotFound} {
		t.Run(http.StatusText(statusCode), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/vms/42" {
					t.Errorf("request = %s %s, want DELETE /vms/42", r.Method, r.URL.Path)
				}
				if got := r.URL.Query().Get("confirm"); got != "web-01" {
					t.Errorf("confirm = %q, want web-01", got)
				}
				w.WriteHeader(statusCode)
			}))
			defer server.Close()

			instance := &InstanceResource{client: testAPIClient(server)}
			state := newInstanceState(t, InstanceResourceModel{
				ID:       types.Int64Value(42),
				Hostname: types.StringValue("web-01"),
				Plan:     types.StringValue("nano"),
				Region:   types.StringValue("montreal"),
				Image:    types.StringValue("debian-13"),
				Billing:  types.StringValue("hourly"),
				IPv4:     types.StringNull(),
			})
			response := resource.DeleteResponse{}
			instance.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
			if response.Diagnostics.HasError() != (statusCode == http.StatusNotFound) {
				t.Errorf("Delete() diagnostics error = %t, want %t", response.Diagnostics.HasError(), statusCode == http.StatusNotFound)
			}
		})
	}
}

func newInstanceState(t *testing.T, model InstanceResourceModel) tfsdk.State {
	t.Helper()

	instance := NewInstanceResource()
	var schemaResponse resource.SchemaResponse
	instance.Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)

	state := tfsdk.State{Schema: schemaResponse.Schema}
	diagnostics := state.Set(context.Background(), &model)
	if diagnostics.HasError() {
		t.Fatalf("initialize resource state: %v", diagnostics)
	}
	return state
}

func newInstancePlan(t *testing.T, model InstanceResourceModel) tfsdk.Plan {
	t.Helper()

	instance := NewInstanceResource()
	var schemaResponse resource.SchemaResponse
	instance.Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)

	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	diagnostics := plan.Set(context.Background(), &model)
	if diagnostics.HasError() {
		t.Fatalf("initialize resource plan: %v", diagnostics)
	}
	return plan
}

func testAPIClient(server *httptest.Server) *client.Client {
	apiClient := client.NewClient(server.URL, "test-token")
	apiClient.HTTPClient = server.Client()
	return apiClient
}

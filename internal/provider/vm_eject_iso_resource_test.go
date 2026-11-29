package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestVMAreaEjectISOLifecycle(t *testing.T) {
	ctx := context.Background()
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /vms/7/actions":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if !reflect.DeepEqual(body, map[string]string{"type": "eject_iso"}) {
				t.Errorf("unexpected action body: %v", body)
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"data":{"action":{"id":42}}}`))
		case "GET /actions/42":
			_, _ = w.Write([]byte(`{"data":{"status":"completed"}}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	r := NewVMAreaEjectISOResource()
	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: testAPIClient(server)}, &resource.ConfigureResponse{})
	var metadata resource.MetadataResponse
	r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "ffxf"}, &metadata)
	if metadata.TypeName != "ffxf_vm_eject_iso" {
		t.Fatalf("type name: %q", metadata.TypeName)
	}
	model := VMAreaEjectISOModel{VMID: types.Int64Value(7), Trigger: types.StringValue("done")}
	plan := vmAreaResourcePlan(t, r, &model)
	create := resource.CreateResponse{State: vmAreaResourceState(t, r, &VMAreaEjectISOModel{})}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &create)
	if create.Diagnostics.HasError() {
		t.Fatal(create.Diagnostics)
	}
	var result VMAreaEjectISOModel
	if diags := create.State.Get(ctx, &result); diags.HasError() || !result.VMID.Equal(model.VMID) || !result.Trigger.Equal(model.Trigger) {
		t.Fatalf("state=%#v diagnostics=%v", result, diags)
	}

	read := resource.ReadResponse{State: create.State}
	r.Read(ctx, resource.ReadRequest{State: create.State}, &read)
	if read.Diagnostics.HasError() {
		t.Fatal(read.Diagnostics)
	}
	r.Delete(ctx, resource.DeleteRequest{State: read.State}, &resource.DeleteResponse{})
	if !reflect.DeepEqual(requests, []string{"POST /vms/7/actions", "GET /actions/42"}) {
		t.Fatalf("unexpected requests: %v", requests)
	}
}

func TestVMAreaEjectISOReplacement(t *testing.T) {
	ctx := context.Background()
	r := NewVMAreaEjectISOResource()
	var response resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &response)
	trigger := response.Schema.Attributes["trigger"].(schema.StringAttribute)
	vmID := response.Schema.Attributes["vm_id"].(schema.Int64Attribute)
	if !trigger.Required || !vmID.Required || len(trigger.PlanModifiers) != 1 || len(vmID.PlanModifiers) != 1 {
		t.Fatal("VM ID and trigger must be required and have replacement modifiers")
	}
	old := VMAreaEjectISOModel{VMID: types.Int64Value(7), Trigger: types.StringValue("first")}
	newModel := VMAreaEjectISOModel{VMID: types.Int64Value(8), Trigger: types.StringValue("second")}
	state := vmAreaResourceState(t, r, &old)
	plan := vmAreaResourcePlan(t, r, &newModel)
	var stringResp planmodifier.StringResponse
	trigger.PlanModifiers[0].PlanModifyString(ctx, planmodifier.StringRequest{State: state, Plan: plan, StateValue: old.Trigger, PlanValue: newModel.Trigger}, &stringResp)
	if stringResp.Diagnostics.HasError() || !stringResp.RequiresReplace {
		t.Fatalf("trigger replacement: %+v", stringResp)
	}
	var intResp planmodifier.Int64Response
	vmID.PlanModifiers[0].PlanModifyInt64(ctx, planmodifier.Int64Request{State: state, Plan: plan, StateValue: old.VMID, PlanValue: newModel.VMID}, &intResp)
	if intResp.Diagnostics.HasError() || !intResp.RequiresReplace {
		t.Fatalf("VM ID replacement: %+v", intResp)
	}
	var unchanged planmodifier.StringResponse
	trigger.PlanModifiers[0].PlanModifyString(ctx, planmodifier.StringRequest{State: state, Plan: vmAreaResourcePlan(t, r, &old), StateValue: old.Trigger, PlanValue: old.Trigger}, &unchanged)
	if unchanged.Diagnostics.HasError() || unchanged.RequiresReplace {
		t.Fatalf("unchanged trigger replacement: %+v", unchanged)
	}
}

func TestVMAreaEjectISOErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		code int
	}{
		{"request failure", `{"error":{"message":"failed"}}`, http.StatusInternalServerError},
		{"wait failure", `{"data":{"action":{"id":42}}}`, http.StatusAccepted},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.code)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			r := NewVMAreaEjectISOResource()
			r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: testAPIClient(server)}, &resource.ConfigureResponse{})
			model := VMAreaEjectISOModel{VMID: types.Int64Value(7), Trigger: types.StringValue("done")}
			resp := resource.CreateResponse{State: vmAreaResourceState(t, r, &VMAreaEjectISOModel{})}
			r.Create(ctx, resource.CreateRequest{Plan: vmAreaResourcePlan(t, r, &model)}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error diagnostic")
			}
		})
	}
}

func TestVMAreaEjectISOWithoutActionID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/vms/7/actions" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"data":{"action":{"id":0}}}`))
	}))
	defer server.Close()
	ctx := context.Background()
	r := NewVMAreaEjectISOResource()
	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: testAPIClient(server)}, &resource.ConfigureResponse{})
	model := VMAreaEjectISOModel{VMID: types.Int64Value(7), Trigger: types.StringValue("done")}
	resp := resource.CreateResponse{State: vmAreaResourceState(t, r, &VMAreaEjectISOModel{})}
	r.Create(ctx, resource.CreateRequest{Plan: vmAreaResourcePlan(t, r, &model)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var result VMAreaEjectISOModel
	if diags := resp.State.Get(ctx, &result); diags.HasError() || !result.Trigger.Equal(model.Trigger) {
		t.Fatalf("state=%#v diagnostics=%v", result, diags)
	}
}

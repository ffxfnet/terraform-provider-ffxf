package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestFirewallUpdatePreservesObservedFields(t *testing.T) {
	const response = `{"data":{"id":1,"name":"renamed","private_network":true,"rules":[{"direction":"out","protocol":"tcp","action":"deny","enabled":false}],"members":[]}}`
	var body struct {
		PrivateNetwork *bool                 `json:"private_network"`
		Rules          []client.FirewallRule `json:"rules"`
	}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPut {
			t.Errorf("unexpected method %s", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()
	ctx := context.Background()
	r := NewFirewallResource().(*FirewallResource)
	r.Configure(ctx, resource.ConfigureRequest{ProviderData: testAPIClient(server)}, &resource.ConfigureResponse{})
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)
	off, on := false, true
	var current FirewallResourceModel
	var diagnostics diag.Diagnostics
	setFirewallModel(ctx, &current, client.Firewall{ID: 1, Name: "old", PrivateNetwork: &on,
		Rules: []client.FirewallRule{{Direction: "out", Protocol: "tcp", Action: "deny", Enabled: &off}}}, &diagnostics)
	var rules []FirewallRuleModel
	diagnostics.Append(current.Rules.ElementsAs(ctx, &rules, false)...)
	rules[0].Direction, rules[0].Action, rules[0].Enabled = types.StringUnknown(), types.StringUnknown(), types.BoolUnknown()
	planned := current
	planned.Name = types.StringValue("renamed")
	planned.PrivateNetwork = types.BoolUnknown()
	var diags diag.Diagnostics
	planned.Rules, diags = types.ListValueFrom(ctx, firewallRuleObjectType(), rules)
	diagnostics.Append(diags...)
	state := tfsdk.State{Schema: schema.Schema}
	plan := tfsdk.Plan{Schema: schema.Schema}
	diagnostics.Append(state.Set(ctx, &current)...)
	diagnostics.Append(plan.Set(ctx, &planned)...)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	result := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &result)
	if result.Diagnostics.HasError() {
		t.Fatal(result.Diagnostics)
	}
	if body.PrivateNetwork != nil || len(body.Rules) != 1 || body.Rules[0].Direction != "out" ||
		body.Rules[0].Action != "deny" || body.Rules[0].Enabled == nil || *body.Rules[0].Enabled {
		t.Fatalf("update request = %#v", body)
	}
	var actual FirewallResourceModel
	result.Diagnostics.Append(result.State.Get(ctx, &actual)...)
	if result.Diagnostics.HasError() || !actual.PrivateNetwork.ValueBool() {
		t.Fatalf("update state = %#v, %v", actual, result.Diagnostics)
	}
	rules[0].Protocol = types.StringValue("udp")
	planned.Rules, diags = types.ListValueFrom(ctx, firewallRuleObjectType(), rules)
	diagnostics.Append(diags...)
	diagnostics.Append(plan.Set(ctx, &planned)...)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	blocked := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &blocked)
	if !blocked.Diagnostics.HasError() || requests != 1 {
		t.Fatalf("ambiguous update diagnostics = %v, requests = %d", blocked.Diagnostics, requests)
	}
}

func TestFirewallUpdateDoesNotTransferAmbiguousRuleFields(t *testing.T) {
	ctx := context.Background()
	off := false
	var current FirewallResourceModel
	var diagnostics diag.Diagnostics
	setFirewallModel(ctx, &current, client.Firewall{Rules: []client.FirewallRule{
		{Direction: "in", Protocol: "tcp", Action: "deny", Enabled: &off},
		{Direction: "out", Protocol: "udp", Action: "allow", Enabled: &off},
	}}, &diagnostics)
	var prior []FirewallRuleModel
	diagnostics.Append(current.Rules.ElementsAs(ctx, &prior, false)...)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	makePlan := func(models []FirewallRuleModel) types.List {
		t.Helper()
		plan, diags := types.ListValueFrom(ctx, firewallRuleObjectType(), models)
		if diags.HasError() {
			t.Fatal(diags)
		}
		return plan
	}
	tests := []struct {
		name  string
		model []FirewallRuleModel
	}{
		{"unrelated replacement", []FirewallRuleModel{{Direction: types.StringValue("in"), Protocol: types.StringValue("icmp"), Action: types.StringUnknown(), Enabled: types.BoolUnknown(), Sources: prior[0].Sources, Destinations: prior[0].Destinations}, prior[1]}},
		{"changed and reordered", []FirewallRuleModel{{Direction: types.StringValue("out"), Protocol: types.StringValue("udp"), Ports: types.StringValue("53"), Action: types.StringUnknown(), Enabled: types.BoolUnknown(), Sources: prior[1].Sources, Destinations: prior[1].Destinations}, prior[0]}},
		{"duplicate planned match", []FirewallRuleModel{{Direction: types.StringValue("in"), Protocol: types.StringValue("tcp"), Action: types.StringUnknown(), Enabled: types.BoolUnknown(), Sources: prior[0].Sources, Destinations: prior[0].Destinations}, prior[0]}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var diags diag.Diagnostics
			rules, ok := firewallRulesForUpdate(ctx, makePlan(test.model), current.Rules, &diags)
			if ok || rules != nil || !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), "action, enabled") {
				t.Fatalf("rules = %#v, ok = %v, diagnostics = %v", rules, ok, diags)
			}
		})
	}
	t.Run("duplicate previous match", func(t *testing.T) {
		previous := makePlan([]FirewallRuleModel{prior[0], prior[0]})
		model := prior[0]
		model.Action, model.Enabled = types.StringUnknown(), types.BoolUnknown()
		var diags diag.Diagnostics
		_, ok := firewallRulesForUpdate(ctx, makePlan([]FirewallRuleModel{model}), previous, &diags)
		if ok || !diags.HasError() {
			t.Fatalf("ok = %v, diagnostics = %v", ok, diags)
		}
	})
	t.Run("explicit in-place edit", func(t *testing.T) {
		model := prior[0]
		model.Ports = types.StringValue("443")
		var diags diag.Diagnostics
		rules, ok := firewallRulesForUpdate(ctx, makePlan([]FirewallRuleModel{model, prior[1]}), current.Rules, &diags)
		if !ok || diags.HasError() || rules[0].Action != "deny" || rules[0].Enabled == nil || *rules[0].Enabled || *rules[0].Ports != "443" {
			t.Fatalf("rules = %#v, ok = %v, diagnostics = %v", rules, ok, diags)
		}
	})
	t.Run("new firewall rules use defaults", func(t *testing.T) {
		model := prior[0]
		model.Action, model.Enabled = types.StringUnknown(), types.BoolUnknown()
		var diags diag.Diagnostics
		rules, ok := firewallRulesForUpdate(ctx, makePlan([]FirewallRuleModel{model}), makePlan(nil), &diags)
		if !ok || diags.HasError() || rules[0].Action != "" || rules[0].Enabled != nil {
			t.Fatalf("rules = %#v, ok = %v, diagnostics = %v", rules, ok, diags)
		}
	})
}

func TestFirewallParityReadAndUpdate(t *testing.T) {
	ctx := context.Background()
	off, on := false, true
	api := client.Firewall{ID: 1, Name: "edge", PrivateNetwork: &on, Rules: []client.FirewallRule{
		{Direction: "in", Protocol: "tcp", Action: "deny", Enabled: &off},
		{Direction: "out", Protocol: "udp", Action: "allow", Enabled: &on},
	}}
	var state FirewallResourceModel
	var diagnostics diag.Diagnostics
	setFirewallModel(ctx, &state, api, &diagnostics)
	var models []FirewallRuleModel
	diagnostics.Append(state.Rules.ElementsAs(ctx, &models, false)...)
	if diagnostics.HasError() || !state.PrivateNetwork.ValueBool() || models[0].Action.ValueString() != "deny" || models[0].Enabled.ValueBool() {
		t.Fatalf("read = %#v, %#v, %v", state, models, diagnostics)
	}
	// Plan values may be unknown on an update. Preserve the observed values
	// even when the rules have been reordered.
	models[0], models[1] = models[1], models[0]
	for i := range models {
		models[i].Action = types.StringUnknown()
		models[i].Enabled = types.BoolUnknown()
	}
	plan, diags := types.ListValueFrom(ctx, firewallRuleObjectType(), models)
	diagnostics.Append(diags...)
	rules, ok := firewallRulesForUpdate(ctx, plan, state.Rules, &diagnostics)
	if !ok || diagnostics.HasError() || rules[0].Direction != "out" || rules[0].Action != "allow" || !*rules[0].Enabled ||
		rules[1].Action != "deny" || *rules[1].Enabled {
		t.Fatalf("update = %#v, %v", rules, diagnostics)
	}
	models[1].Action, models[1].Enabled = types.StringNull(), types.BoolNull()
	plan, diags = types.ListValueFrom(ctx, firewallRuleObjectType(), models)
	diagnostics.Append(diags...)
	rules, ok = firewallRulesForUpdate(ctx, plan, state.Rules, &diagnostics)
	if !ok || diagnostics.HasError() || rules[1].Action != "deny" || rules[1].Enabled == nil || *rules[1].Enabled {
		t.Fatalf("update with omitted values = %#v, %v", rules, diagnostics)
	}
	legacy := FirewallResourceModel{}
	setFirewallModel(ctx, &legacy, client.Firewall{Rules: []client.FirewallRule{{Protocol: "icmp"}}}, &diagnostics)
	var legacyRules []FirewallRuleModel
	diagnostics.Append(legacy.Rules.ElementsAs(ctx, &legacyRules, false)...)
	if diagnostics.HasError() || legacy.PrivateNetwork.ValueBool() || legacyRules[0].Action.ValueString() != "allow" || !legacyRules[0].Enabled.ValueBool() {
		t.Fatalf("legacy = %#v, %#v, %v", legacy, legacyRules, diagnostics)
	}
}

func TestFirewallInventoryIncludesOrderedRules(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"quota":10,"data":[{"id":1,"name":"edge","private_network":true,"rules":[{"direction":"in","protocol":"tcp","action":"deny","enabled":false},{"direction":"out","protocol":"udp","action":"allow","enabled":true}]}]}`))
	}))
	defer server.Close()
	ctx := context.Background()
	ds := NewFirewallsDataSource().(*FirewallsDataSource)
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: testAPIClient(server)}, &datasource.ConfigureResponse{})
	var schema datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schema)
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema}}
	ds.Read(ctx, datasource.ReadRequest{}, &response)
	var data FirewallsDataSourceModel
	response.Diagnostics.Append(response.State.Get(ctx, &data)...)
	var inventory []FirewallInventoryModel
	response.Diagnostics.Append(data.Firewalls.ElementsAs(ctx, &inventory, false)...)
	if response.Diagnostics.HasError() || len(inventory) != 1 || !inventory[0].PrivateNetwork.ValueBool() {
		t.Fatalf("inventory = %#v, %v", inventory, response.Diagnostics)
	}
	var rules []FirewallRuleModel
	response.Diagnostics.Append(inventory[0].Rules.ElementsAs(ctx, &rules, false)...)
	if response.Diagnostics.HasError() || len(rules) != 2 || rules[0].Action.ValueString() != "deny" || rules[0].Enabled.ValueBool() || rules[1].Direction.ValueString() != "out" {
		t.Fatalf("rules = %#v, %v", rules, response.Diagnostics)
	}
}

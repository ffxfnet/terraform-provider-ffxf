package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &FirewallResource{}

type FirewallResource struct{ client *client.Client }

type FirewallResourceModel struct {
	ID             types.Int64  `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	PrivateNetwork types.Bool   `tfsdk:"private_network"`
	Rules          types.List   `tfsdk:"rules"`
	Members        types.List   `tfsdk:"members"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

type FirewallRuleModel struct {
	Direction    types.String `tfsdk:"direction"`
	Action       types.String `tfsdk:"action"`
	Enabled      types.Bool   `tfsdk:"enabled"`
	Protocol     types.String `tfsdk:"protocol"`
	Ports        types.String `tfsdk:"ports"`
	Sources      types.List   `tfsdk:"sources"`
	Destinations types.List   `tfsdk:"destinations"`
	Description  types.String `tfsdk:"description"`
}

type FirewallMemberModel struct {
	VM       types.Int64  `tfsdk:"vm"`
	Hostname types.String `tfsdk:"hostname"`
	Status   types.String `tfsdk:"status"`
}

func NewFirewallResource() resource.Resource { return &FirewallResource{} }

func (r *FirewallResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_firewall"
}

func (r *FirewallResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Creates and manages reusable inbound and outbound firewall rules. If rules are omitted, FFXF opens SSH and ping by default; set rules = [] for no rules. Attach the firewall to machines with ffxf_firewall_member.",
		Attributes: map[string]schema.Attribute{
			"id":              schema.Int64Attribute{Computed: true, Description: "Firewall ID assigned by FFXF Cloud."},
			"name":            schema.StringAttribute{Required: true, Description: "Firewall name, up to 64 characters."},
			"private_network": schema.BoolAttribute{Optional: true, Computed: true, Description: "Also filter inbound traffic on private network cards (default false). Outbound traffic to private networks is never filtered."},
			"created_at":      schema.StringAttribute{Computed: true},
			"rules": schema.ListNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Complete ordered set of rules; the first matching enabled rule decides. Omitting sources or destinations allows any address. Enabled outbound allow rules restrict outbound traffic except traffic to private networks, which is never filtered. Outbound deny rules alone do not restrict traffic.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"direction":    schema.StringAttribute{Optional: true, Computed: true, Description: "in (default) or out."},
					"action":       schema.StringAttribute{Optional: true, Computed: true, Description: "allow (default) or deny."},
					"enabled":      schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the rule is applied (default true)."},
					"protocol":     schema.StringAttribute{Required: true, Description: "tcp, udp, icmp, or any."},
					"ports":        schema.StringAttribute{Optional: true, Description: "TCP/UDP ports, comma-separated list, or range."},
					"sources":      schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Inbound source addresses or CIDRs."},
					"destinations": schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Outbound destination addresses or CIDRs."},
					"description":  schema.StringAttribute{Optional: true, Description: "Optional rule label, up to 64 characters."},
				}},
			},
			"members": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Machines attached to this firewall and whether its current rules have been applied.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"vm":       schema.Int64Attribute{Computed: true},
					"hostname": schema.StringAttribute{Computed: true},
					"status":   schema.StringAttribute{Computed: true},
				}},
			},
		},
	}
}

func (r *FirewallResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.client = req.ProviderData.(*client.Client)
	}
}

func (r *FirewallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan FirewallResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules, ok := firewallRulesFromModel(ctx, plan.Rules, &resp.Diagnostics)
	if !ok {
		return
	}
	created, err := r.client.CreateFirewall(ctx, plan.Name.ValueString(), rules, firewallOptionalBool(plan.PrivateNetwork))
	if err != nil {
		resp.Diagnostics.AddError("Error creating FFXF firewall", err.Error())
		return
	}
	setFirewallModel(ctx, &plan, created.Data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state FirewallResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	firewall, err := r.client.GetFirewall(ctx, state.ID.ValueInt64())
	if errors.Is(err, client.ErrNetworkResourceNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading FFXF firewall", err.Error())
		return
	}
	setFirewallModel(ctx, &state, firewall.Data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *FirewallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan FirewallResourceModel
	var state FirewallResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules, ok := firewallRulesForUpdate(ctx, plan.Rules, state.Rules, &resp.Diagnostics)
	if !ok {
		return
	}
	updated, err := r.client.UpdateFirewall(ctx, state.ID.ValueInt64(), plan.Name.ValueString(), rules, firewallOptionalBool(plan.PrivateNetwork))
	if err != nil {
		resp.Diagnostics.AddError("Error updating FFXF firewall", err.Error())
		return
	}
	setFirewallModel(ctx, &plan, updated.Data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state FirewallResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteFirewall(ctx, state.ID.ValueInt64()); err != nil && !errors.Is(err, client.ErrNetworkResourceNotFound) {
		resp.Diagnostics.AddError("Error deleting FFXF firewall", err.Error())
	}
}

func firewallRulesFromModel(ctx context.Context, values types.List, diagnostics *diag.Diagnostics) ([]client.FirewallRule, bool) {
	if values.IsNull() || values.IsUnknown() {
		return nil, true
	}
	var models []FirewallRuleModel
	diagnostics.Append(values.ElementsAs(ctx, &models, false)...)
	if diagnostics.HasError() {
		return nil, false
	}
	rules := make([]client.FirewallRule, 0, len(models))
	for _, model := range models {
		direction := model.Direction.ValueString()
		if direction == "" {
			direction = "in"
		}
		rule := client.FirewallRule{Direction: direction, Protocol: model.Protocol.ValueString()}
		if !model.Action.IsNull() && !model.Action.IsUnknown() {
			rule.Action = model.Action.ValueString()
		}
		rule.Enabled = firewallOptionalBool(model.Enabled)
		if !model.Ports.IsNull() && !model.Ports.IsUnknown() {
			value := model.Ports.ValueString()
			rule.Ports = &value
		}
		if !model.Description.IsNull() && !model.Description.IsUnknown() {
			value := model.Description.ValueString()
			rule.Description = &value
		}
		if !model.Sources.IsNull() && !model.Sources.IsUnknown() {
			diagnostics.Append(model.Sources.ElementsAs(ctx, &rule.Sources, false)...)
		}
		if !model.Destinations.IsNull() && !model.Destinations.IsUnknown() {
			diagnostics.Append(model.Destinations.ElementsAs(ctx, &rule.Destinations, false)...)
		}
		rules = append(rules, rule)
	}
	return rules, !diagnostics.HasError()
}

func firewallRulesForUpdate(ctx context.Context, planned, previous types.List, diagnostics *diag.Diagnostics) ([]client.FirewallRule, bool) {
	rules, ok := firewallRulesFromModel(ctx, planned, diagnostics)
	if !ok || rules == nil || previous.IsNull() || previous.IsUnknown() {
		return rules, ok
	}
	var planModels, priorModels []FirewallRuleModel
	diagnostics.Append(planned.ElementsAs(ctx, &planModels, false)...)
	diagnostics.Append(previous.ElementsAs(ctx, &priorModels, false)...)
	if diagnostics.HasError() {
		return nil, false
	}
	for i, model := range planModels {
		var unspecified []string
		if model.Direction.IsUnknown() || model.Direction.IsNull() {
			unspecified = append(unspecified, "direction")
		}
		if model.Action.IsUnknown() || model.Action.IsNull() {
			unspecified = append(unspecified, "action")
		}
		if model.Enabled.IsUnknown() || model.Enabled.IsNull() {
			unspecified = append(unspecified, "enabled")
		}
		if len(unspecified) == 0 || len(priorModels) == 0 {
			continue
		}
		match := -1
		for j, prior := range priorModels {
			if sameFirewallRule(model, prior) {
				if match != -1 {
					match = -1
					break
				}
				match = j
			}
		}
		if match >= 0 {
			for j, other := range planModels {
				if j != i && sameFirewallRule(other, priorModels[match]) {
					match = -1
					break
				}
			}
		}
		if match < 0 {
			diagnostics.AddError("Ambiguous firewall rule update", fmt.Sprintf(
				"Rule %d cannot be uniquely matched to an existing rule. Set %s explicitly for this rule to avoid changing its behavior inadvertently.",
				i+1, strings.Join(unspecified, ", ")))
			return nil, false
		}
		if model.Direction.IsUnknown() || model.Direction.IsNull() {
			rules[i].Direction = priorModels[match].Direction.ValueString()
		}
		if model.Action.IsUnknown() || model.Action.IsNull() {
			rules[i].Action = priorModels[match].Action.ValueString()
		}
		if model.Enabled.IsUnknown() || model.Enabled.IsNull() {
			rules[i].Enabled = firewallOptionalBool(priorModels[match].Enabled)
		}
	}
	return rules, true
}

func sameFirewallRule(a, b FirewallRuleModel) bool {
	return (a.Direction.IsUnknown() || a.Direction.IsNull() || a.Direction.Equal(b.Direction)) && a.Protocol.Equal(b.Protocol) && a.Ports.Equal(b.Ports) &&
		a.Sources.Equal(b.Sources) && a.Destinations.Equal(b.Destinations) && a.Description.Equal(b.Description)
}

func setFirewallModel(ctx context.Context, state *FirewallResourceModel, firewall client.Firewall, diagnostics *diag.Diagnostics) {
	state.ID = types.Int64Value(firewall.ID)
	state.Name = types.StringValue(firewall.Name)
	if firewall.PrivateNetwork != nil {
		state.PrivateNetwork = types.BoolValue(*firewall.PrivateNetwork)
	} else if state.PrivateNetwork.IsNull() || state.PrivateNetwork.IsUnknown() {
		state.PrivateNetwork = types.BoolValue(false)
	}
	state.CreatedAt = types.StringValue(firewall.CreatedAt)
	var prior []FirewallRuleModel
	if !state.Rules.IsNull() && !state.Rules.IsUnknown() {
		diagnostics.Append(state.Rules.ElementsAs(ctx, &prior, false)...)
	}
	models := make([]FirewallRuleModel, 0, len(firewall.Rules))
	for i, rule := range firewall.Rules {
		direction := rule.Direction
		if direction == "" {
			direction = "in"
		}
		action := rule.Action
		if action == "" {
			action = "allow"
		}
		enabled := true
		if rule.Enabled != nil {
			enabled = *rule.Enabled
		}
		model := FirewallRuleModel{Direction: types.StringValue(direction), Action: types.StringValue(action), Enabled: types.BoolValue(enabled), Protocol: types.StringValue(rule.Protocol), Ports: types.StringNull(), Description: types.StringNull()}
		if rule.Ports != nil {
			model.Ports = types.StringValue(*rule.Ports)
		}
		if rule.Description != nil {
			model.Description = types.StringValue(*rule.Description)
		}
		model.Sources = firewallStringList(ctx, rule.Sources, diagnostics)
		model.Destinations = firewallStringList(ctx, rule.Destinations, diagnostics)
		// The API expands an omitted list to "anywhere"; keep it null when the configuration left it out.
		if i < len(prior) {
			model.Sources = keepOmittedAnywhere(prior[i].Sources, rule.Sources, model.Sources)
			model.Destinations = keepOmittedAnywhere(prior[i].Destinations, rule.Destinations, model.Destinations)
		}
		models = append(models, model)
	}
	rules, diags := types.ListValueFrom(ctx, firewallRuleObjectType(), models)
	diagnostics.Append(diags...)
	state.Rules = rules
	members := make([]FirewallMemberModel, 0, len(firewall.Members))
	for _, member := range firewall.Members {
		members = append(members, FirewallMemberModel{VM: types.Int64Value(member.VM), Hostname: types.StringValue(member.Hostname), Status: types.StringValue(member.Status)})
	}
	memberTypes := map[string]attr.Type{"vm": types.Int64Type, "hostname": types.StringType, "status": types.StringType}
	memberList, memberDiags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: memberTypes}, members)
	diagnostics.Append(memberDiags...)
	state.Members = memberList
}

func firewallRuleObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"direction": types.StringType, "action": types.StringType, "enabled": types.BoolType, "protocol": types.StringType, "ports": types.StringType,
		"sources": types.ListType{ElemType: types.StringType}, "destinations": types.ListType{ElemType: types.StringType}, "description": types.StringType,
	}}
}

func firewallOptionalBool(value types.Bool) *bool {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	v := value.ValueBool()
	return &v
}

func firewallStringList(ctx context.Context, values []string, diagnostics *diag.Diagnostics) types.List {
	list, diags := types.ListValueFrom(ctx, types.StringType, values)
	diagnostics.Append(diags...)
	return list
}

func keepOmittedAnywhere(prior types.List, api []string, current types.List) types.List {
	if prior.IsUnknown() || !isAnywhere(api) {
		return current
	}
	if prior.IsNull() {
		return types.ListNull(types.StringType)
	}
	if len(prior.Elements()) == 0 {
		return prior
	}
	return current
}

func isAnywhere(addresses []string) bool {
	if len(addresses) == 0 {
		return true
	}
	if len(addresses) != 2 {
		return false
	}
	return (addresses[0] == "0.0.0.0/0" && addresses[1] == "::/0") || (addresses[0] == "::/0" && addresses[1] == "0.0.0.0/0")
}

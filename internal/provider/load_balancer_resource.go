package provider

import (
	"context"
	"errors"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &LoadBalancerResource{}

type LoadBalancerResource struct{ client *client.Client }

type LoadBalancerResourceModel struct {
	ID            types.Int64  `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	VPC           types.Int64  `tfsdk:"vpc"`
	Status        types.String `tfsdk:"status"`
	IPv4          types.String `tfsdk:"ipv4"`
	IPv6          types.String `tfsdk:"ipv6"`
	DNSName       types.String `tfsdk:"dns_name"`
	ConfigApplied types.Bool   `tfsdk:"config_applied"`
	LastSeenAt    types.String `tfsdk:"last_seen_at"`
	LastError     types.String `tfsdk:"last_error"`
	CreatedAt     types.String `tfsdk:"created_at"`
	Certificates  types.List   `tfsdk:"certificates"`
	Billing       types.Object `tfsdk:"billing"`
	BillingMode   types.String `tfsdk:"billing_mode"`
	Coupon        types.String `tfsdk:"coupon"`
}

type LoadBalancerCertificateModel struct {
	Hostname  types.String `tfsdk:"hostname"`
	Status    types.String `tfsdk:"status"`
	ExpiresAt types.String `tfsdk:"expires_at"`
	Error     types.String `tfsdk:"error"`
}

func NewLoadBalancerResource() resource.Resource { return &LoadBalancerResource{} }

func (r *LoadBalancerResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (r *LoadBalancerResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Creates and manages a metered FFXF Cloud load balancer in a private network. Configure pools and listeners with their dedicated resources.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.Int64Attribute{Computed: true},
			"name":           schema.StringAttribute{Required: true, Description: "Load balancer name, up to 64 characters."},
			"vpc":            schema.Int64Attribute{Required: true, Description: "Private network ID whose machines may be targets.", PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}},
			"status":         schema.StringAttribute{Computed: true},
			"ipv4":           schema.StringAttribute{Computed: true},
			"ipv6":           schema.StringAttribute{Computed: true},
			"dns_name":       schema.StringAttribute{Computed: true},
			"config_applied": schema.BoolAttribute{Computed: true},
			"last_seen_at":   schema.StringAttribute{Computed: true},
			"last_error":     schema.StringAttribute{Computed: true},
			"created_at":     schema.StringAttribute{Computed: true},
			"billing_mode":   schema.StringAttribute{Optional: true, Description: "Creation billing period: hourly (default), monthly, or yearly. Changes require replacement.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"coupon":         schema.StringAttribute{Optional: true, Description: "Creation promo code for the first monthly or yearly period. Changes require replacement.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"certificates": schema.ListNestedAttribute{Computed: true, Description: "Managed HTTPS certificates and their current issuance status.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"hostname": schema.StringAttribute{Computed: true}, "status": schema.StringAttribute{Computed: true},
				"expires_at": schema.StringAttribute{Computed: true}, "error": schema.StringAttribute{Computed: true},
			}}},
			"billing": schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
				"mode": schema.StringAttribute{Computed: true}, "rate": schema.StringAttribute{Computed: true}, "currency": schema.StringAttribute{Computed: true},
				"price": schema.StringAttribute{Computed: true}, "renews_at": schema.StringAttribute{Computed: true},
				"pending_invoice": schema.SingleNestedAttribute{Computed: true, Attributes: map[string]schema.Attribute{
					"id": schema.Int64Attribute{Computed: true}, "mode": schema.StringAttribute{Computed: true}, "url": schema.StringAttribute{Computed: true},
				}},
			}},
		},
	}
}

func (r *LoadBalancerResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.client = req.ProviderData.(*client.Client)
	}
}

func (r *LoadBalancerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LoadBalancerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	options := map[string]any{}
	if !plan.BillingMode.IsNull() && !plan.BillingMode.IsUnknown() {
		options["billing"] = plan.BillingMode.ValueString()
	}
	if !plan.Coupon.IsNull() && !plan.Coupon.IsUnknown() {
		options["coupon"] = plan.Coupon.ValueString()
	}
	lb, err := r.client.CreateLoadBalancer(ctx, plan.Name.ValueString(), plan.VPC.ValueInt64(), uuid.NewString(), options)
	if err != nil {
		resp.Diagnostics.AddError("Error creating FFXF load balancer", err.Error())
		return
	}
	setLoadBalancerModel(ctx, &plan, lb.Data, &resp.Diagnostics)
	if !plan.BillingMode.IsNull() && !plan.BillingMode.IsUnknown() {
		if lb.Data.Billing == nil {
			resp.Diagnostics.AddWarning("Billing period unavailable", "The load balancer was created, but its billing status is unavailable. Check billing in the console.")
		} else if lb.Data.Billing.Mode != plan.BillingMode.ValueString() && (lb.Data.Billing.PendingInvoice == nil || lb.Data.Billing.PendingInvoice.Mode != plan.BillingMode.ValueString()) {
			resp.Diagnostics.AddWarning("Billing period not ordered", "The load balancer was created, but the requested billing period is neither active nor pending. Check billing in the console.")
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LoadBalancerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lb, err := r.client.GetLoadBalancer(ctx, state.ID.ValueInt64())
	if errors.Is(err, client.ErrNetworkResourceNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading FFXF load balancer", err.Error())
		return
	}
	setLoadBalancerModel(ctx, &state, lb.Data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LoadBalancerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LoadBalancerResourceModel
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lb, err := r.client.RenameLoadBalancer(ctx, state.ID.ValueInt64(), plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error renaming FFXF load balancer", err.Error())
		return
	}
	setLoadBalancerModel(ctx, &plan, lb.Data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LoadBalancerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteLoadBalancer(ctx, state.ID.ValueInt64())
	if err != nil && !errors.Is(err, client.ErrNetworkResourceNotFound) {
		resp.Diagnostics.AddError("Error deleting FFXF load balancer", err.Error())
		return
	}
	if err == nil {
		id := state.ID.ValueInt64()
		waitErr := waitUntilGone(ctx, "load balancer", id, func(ctx context.Context) error {
			_, getErr := r.client.GetLoadBalancer(ctx, id)
			return getErr
		})
		if waitErr != nil {
			resp.Diagnostics.AddError("Error waiting for FFXF load balancer deletion", waitErr.Error())
		}
	}
}

func setLoadBalancerModel(ctx context.Context, state *LoadBalancerResourceModel, lb client.LoadBalancer, diagnostics *diag.Diagnostics) {
	state.ID = types.Int64Value(lb.ID)
	state.Name = types.StringValue(lb.Name)
	state.VPC = types.Int64Value(lb.VPC)
	state.Status = types.StringValue(lb.Status)
	state.IPv4 = nullableString(lb.IPv4)
	state.IPv6 = nullableString(lb.IPv6)
	state.DNSName = nullableString(lb.DNSName)
	state.ConfigApplied = types.BoolValue(lb.ConfigApplied)
	state.LastSeenAt = nullableString(lb.LastSeenAt)
	state.LastError = nullableString(lb.LastError)
	state.CreatedAt = types.StringValue(lb.CreatedAt)
	certificates := make([]LoadBalancerCertificateModel, 0, len(lb.Certificates))
	for _, certificate := range lb.Certificates {
		certificates = append(certificates, LoadBalancerCertificateModel{
			Hostname: types.StringValue(certificate.Hostname), Status: types.StringValue(certificate.Status),
			ExpiresAt: nullableString(certificate.ExpiresAt), Error: nullableString(certificate.Error),
		})
	}
	certificateTypes := map[string]attr.Type{"hostname": types.StringType, "status": types.StringType, "expires_at": types.StringType, "error": types.StringType}
	certificateList, certificateDiags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: certificateTypes}, certificates)
	diagnostics.Append(certificateDiags...)
	state.Certificates = certificateList
	invoiceTypes := map[string]attr.Type{"id": types.Int64Type, "mode": types.StringType, "url": types.StringType}
	billingTypes := loadBalancerBillingTypes()
	if lb.Billing == nil {
		state.Billing = types.ObjectNull(billingTypes)
	} else {
		invoice := types.ObjectNull(invoiceTypes)
		if lb.Billing.PendingInvoice != nil {
			var invoiceDiags diag.Diagnostics
			invoice, invoiceDiags = types.ObjectValue(invoiceTypes, map[string]attr.Value{
				"id": types.Int64Value(lb.Billing.PendingInvoice.ID), "mode": types.StringValue(lb.Billing.PendingInvoice.Mode), "url": types.StringValue(lb.Billing.PendingInvoice.URL),
			})
			diagnostics.Append(invoiceDiags...)
		}
		billing, billingDiags := types.ObjectValue(billingTypes, map[string]attr.Value{
			"mode": types.StringValue(lb.Billing.Mode), "rate": nullableString(lb.Billing.Rate), "price": nullableString(lb.Billing.Price), "currency": types.StringValue(lb.Billing.Currency),
			"renews_at": nullableString(lb.Billing.RenewsAt), "pending_invoice": invoice,
		})
		diagnostics.Append(billingDiags...)
		state.Billing = billing
	}
}

func loadBalancerBillingTypes() map[string]attr.Type {
	invoiceTypes := map[string]attr.Type{"id": types.Int64Type, "mode": types.StringType, "url": types.StringType}
	return map[string]attr.Type{"mode": types.StringType, "rate": types.StringType, "price": types.StringType, "currency": types.StringType, "renews_at": types.StringType, "pending_invoice": types.ObjectType{AttrTypes: invoiceTypes}}
}

func nullableString(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(*value)
}

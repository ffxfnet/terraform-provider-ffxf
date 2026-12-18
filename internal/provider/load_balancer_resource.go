package provider

import (
	"context"
	"errors"
	"fmt"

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
	BillingCoupon types.String `tfsdk:"billing_coupon"`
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
			"billing_mode":   schema.StringAttribute{Optional: true, Computed: true, Description: "Billing period: hourly (default), monthly, or yearly. Monthly and yearly periods can be selected after creation; an unpaid invoice leaves the current period active until payment."},
			"coupon":         schema.StringAttribute{Optional: true, Description: "Promo code for the initial monthly or yearly period.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"billing_coupon": schema.StringAttribute{Optional: true, Description: "Promo code for a billing change. A changed value must be applied together with a billing change."},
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
	if !plan.BillingCoupon.IsNull() && !plan.BillingCoupon.IsUnknown() {
		resp.Diagnostics.AddError("Load balancer billing coupon requires an existing billing change", "Use coupon for the initial order or apply billing_coupon together with a billing change after the load balancer has been created.")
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
	requestedBilling := plan.BillingMode
	setLoadBalancerModel(ctx, &plan, lb.Data, &resp.Diagnostics)
	if !requestedBilling.IsNull() && !requestedBilling.IsUnknown() {
		if lb.Data.Billing == nil {
			resp.Diagnostics.AddWarning("Billing period unavailable", "The load balancer was created, but its billing status is unavailable. Check billing in the console.")
		} else if lb.Data.Billing.Mode != requestedBilling.ValueString() && (lb.Data.Billing.PendingInvoice == nil || lb.Data.Billing.PendingInvoice.Mode != requestedBilling.ValueString()) {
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
	billingChanged := !plan.BillingMode.IsNull() && !plan.BillingMode.IsUnknown() &&
		(state.BillingMode.IsNull() || state.BillingMode.IsUnknown() || !plan.BillingMode.Equal(state.BillingMode))
	billingCouponChanged := !plan.BillingCoupon.IsUnknown() && !plan.BillingCoupon.Equal(state.BillingCoupon)
	if billingCouponChanged && !billingChanged {
		resp.Diagnostics.AddError("Load balancer billing coupon requires a billing change", "A promo code can only be applied when changing the billing period. Change billing in the same apply or restore the existing billing_coupon configuration.")
		return
	}
	if !plan.Name.Equal(state.Name) {
		lb, err := r.client.RenameLoadBalancer(ctx, state.ID.ValueInt64(), plan.Name.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error renaming FFXF load balancer", err.Error())
			return
		}
		setLoadBalancerModel(ctx, &state, lb.Data, &resp.Diagnostics)
	}
	if billingChanged {
		var coupon *string
		if billingCouponChanged && !plan.BillingCoupon.IsNull() {
			value := plan.BillingCoupon.ValueString()
			coupon = &value
		}
		result, err := r.client.ChangeLoadBalancerBilling(ctx, state.ID.ValueInt64(), plan.BillingMode.ValueString(), coupon, uuid.NewString())
		if err != nil {
			resp.Diagnostics.AddError("Error changing FFXF load balancer billing", err.Error())
			return
		}
		if !result.Data.Paid && result.Data.Invoice != nil {
			resp.Diagnostics.AddWarning("FFXF load balancer billing change awaiting payment", fmt.Sprintf("Pay invoice %d at %s before the new billing period starts.", result.Data.Invoice.ID, result.Data.Invoice.URL))
		}
		lb, err := r.client.GetLoadBalancer(ctx, state.ID.ValueInt64())
		if err != nil {
			resp.Diagnostics.AddError("Error reading updated FFXF load balancer billing", err.Error())
			return
		}
		setLoadBalancerModel(ctx, &state, lb.Data, &resp.Diagnostics)
		state.BillingMode = plan.BillingMode
	}
	plan.Billing = state.Billing
	plan.BillingMode = state.BillingMode
	plan.Status = state.Status
	plan.IPv4 = state.IPv4
	plan.IPv6 = state.IPv6
	plan.DNSName = state.DNSName
	plan.ConfigApplied = state.ConfigApplied
	plan.LastSeenAt = state.LastSeenAt
	plan.LastError = state.LastError
	plan.CreatedAt = state.CreatedAt
	plan.Certificates = state.Certificates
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
		if state.BillingMode.IsUnknown() {
			state.BillingMode = types.StringNull()
		}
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
		if lb.Billing.PendingInvoice != nil && lb.Billing.PendingInvoice.Mode != "" {
			state.BillingMode = types.StringValue(lb.Billing.PendingInvoice.Mode)
		} else if lb.Billing.Mode != "" {
			state.BillingMode = types.StringValue(lb.Billing.Mode)
		}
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

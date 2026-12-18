package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
)

var _ resource.Resource = &InstanceResource{}

type InstanceResource struct {
	client *client.Client
}

func NewInstanceResource() resource.Resource {
	return &InstanceResource{}
}

type InstanceResourceModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Hostname          types.String `tfsdk:"hostname"`
	Plan              types.String `tfsdk:"plan"`
	Region            types.String `tfsdk:"region"`
	Image             types.String `tfsdk:"image"`
	Billing           types.String `tfsdk:"billing"`
	Coupon            types.String `tfsdk:"coupon"`
	BillingCoupon     types.String `tfsdk:"billing_coupon"`
	IPv4              types.String `tfsdk:"ipv4"`
	VPC               types.Int64  `tfsdk:"vpc"`
	VPCIP             types.String `tfsdk:"vpc_ip"`
	ExtraDiskGB       types.Int64  `tfsdk:"extra_disk_gb"`
	DiskGB            types.Int64  `tfsdk:"disk_gb"`
	DiskResize        types.String `tfsdk:"disk_resize"`
	VMAreaSSHKeys     []string     `tfsdk:"ssh_keys"`
	VMAreaDestroyWhen types.String `tfsdk:"destroy_when"`
}

func (r *InstanceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_instance"
}

func (r *InstanceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Creates and manages an FFXF Cloud virtual machine. Choose a plan, region, and image that are available together in your account. When the machine quota is reached, the API error includes details.increase_url for the console quota request flow. Changing the plan, region, or image replaces the machine; changing the hostname and billing period updates it in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:      true,
				Description:   "Numeric ID assigned to the virtual machine by FFXF Cloud.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"hostname": schema.StringAttribute{
				Required:    true,
				Description: "Machine hostname. Hostname changes are applied in place.",
			},
			"plan": schema.StringAttribute{
				Required:      true,
				Description:   "Plan slug to provision. Select a plan available in the chosen region and compatible with the image.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"region": schema.StringAttribute{
				Required:      true,
				Description:   "Region slug where the machine will run. The plan and image must both be available in this region.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"image": schema.StringAttribute{
				Required:      true,
				Description:   "Image slug for the operating system or application image to install. It must be compatible with the selected plan and region.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"billing": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Billing mode: hourly (default), monthly, or yearly. Monthly and yearly billing can be selected after creation; an unpaid invoice leaves the current period active until payment.",
			},
			"coupon": schema.StringAttribute{
				Optional:      true,
				Description:   "Promo code for the initial monthly or yearly period.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"billing_coupon": schema.StringAttribute{
				Optional:    true,
				Description: "Promo code for a billing change. A changed value must be applied together with a billing change.",
			},
			"ipv4": schema.StringAttribute{
				Computed:      true,
				Description:   "Public IPv4 address assigned to the machine, when available.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"vpc": schema.Int64Attribute{
				Optional: true, Description: "Private network ID to attach at creation. This creation-only setting is not refreshed for network drift; do not manage the same attachment with ffxf_vpc_member.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"vpc_ip": schema.StringAttribute{
				Optional: true, Description: "Private IPv4 address to request at creation; requires vpc. This creation-only setting is not refreshed for network drift. Changing it replaces the machine.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"extra_disk_gb": schema.Int64Attribute{
				Optional: true, Description: "Total extra system disk in GB above the plan, selected from the plan's extra_disk options. Increases are applied in place; disks cannot shrink. A pending invoice must be paid before growth completes. Growing the disk requires the `vm.disk:update` policy action; `vm:update` alone is not sufficient.",
			},
			"disk_gb":     schema.Int64Attribute{Computed: true, Description: "System disk size in GB, including the extra disk."},
			"disk_resize": schema.StringAttribute{Computed: true, Description: "Disk growth status: resizing, restart_to_use, or null. Linux needs a restart; on Windows extend the volume."},
			"ssh_keys": schema.SetAttribute{
				Optional: true, ElementType: types.StringType,
				Description:   "Account SSH key fingerprints or IDs to install when provisioning. Changing this value replaces the machine.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
			},
			"destroy_when": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("now"),
				Description: "When to terminate the machine: now (default) or period_end. Immediate cancellation of a prepaid period may return unused time as account credit.",
				Validators:  []validator.String{VMAreaStringOneOfValidator{Values: []string{"now", "period_end"}}},
			},
		},
	}
}

func (r *InstanceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	r.client = req.ProviderData.(*client.Client)
}

func (r *InstanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan InstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.BillingCoupon.IsNull() && !plan.BillingCoupon.IsUnknown() {
		resp.Diagnostics.AddError("VM billing coupon requires an existing billing change", "Use coupon for the initial order or apply billing_coupon together with a billing change after the VM has been created.")
		return
	}
	if !plan.VPCIP.IsNull() && (plan.VPC.IsNull() || plan.VPC.ValueInt64() <= 0) {
		resp.Diagnostics.AddError("Invalid private network", "vpc_ip requires a positive vpc ID.")
		return
	}
	if !plan.VPC.IsNull() && plan.VPC.ValueInt64() <= 0 {
		resp.Diagnostics.AddError("Invalid private network", "vpc must be a positive ID.")
		return
	}
	if !plan.ExtraDiskGB.IsNull() && plan.ExtraDiskGB.ValueInt64() < 0 {
		resp.Diagnostics.AddError("Invalid extra disk size", "extra_disk_gb cannot be negative.")
		return
	}

	billingMode := "hourly"
	if !plan.Billing.IsNull() {
		billingMode = plan.Billing.ValueString()
	}

	// 1. Appel HTTP de création
	idempotencyKey := uuid.New().String()
	input := client.CreateVmRequest{
		Plan:     plan.Plan.ValueString(),
		Region:   plan.Region.ValueString(),
		Image:    plan.Image.ValueString(),
		Hostname: plan.Hostname.ValueString(),
		Billing:  billingMode,
		SSHKeys:  plan.VMAreaSSHKeys,
	}
	if !plan.Coupon.IsNull() && !plan.Coupon.IsUnknown() {
		input.Coupon = plan.Coupon.ValueString()
	}
	if !plan.VPC.IsNull() {
		vpc := plan.VPC.ValueInt64()
		input.VPC = &vpc
	}
	if !plan.VPCIP.IsNull() {
		ip := plan.VPCIP.ValueString()
		input.VPCIP = &ip
	}
	if !plan.ExtraDiskGB.IsNull() {
		disk := plan.ExtraDiskGB.ValueInt64()
		input.ExtraDiskGB = &disk
	}
	res, err := r.client.CreateVM(ctx, input, idempotencyKey)

	if err != nil {
		resp.Diagnostics.AddError("Error creating FFXF VM", err.Error())
		return
	}

	plan.ID = types.Int64Value(int64(res.Data.VM.ID))
	plan.Billing = types.StringValue(billingMode)
	plan.IPv4 = nullableString(res.Data.VM.IPv4)
	setInstanceDiskComputed(&plan, res.Data.VM.Specs)
	if res.Data.Invoice != nil {
		resp.Diagnostics.AddWarning("FFXF VM awaiting payment", fmt.Sprintf("The machine will not be provisioned until invoice %d is paid: %s", res.Data.Invoice.ID, res.Data.Invoice.URL))
	}

	if res.Data.Action.ID != 0 {
		err = r.client.WaitForAction(ctx, res.Data.Action.ID)
		if err != nil {
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Error deploying VM", err.Error())
			return
		}
		if vm, err := r.client.GetVM(ctx, plan.ID.ValueInt64()); err == nil {
			setInstanceModelFromVM(&plan, vm.Data)
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *InstanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state InstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vm, err := r.client.GetVM(ctx, state.ID.ValueInt64())
	if errors.Is(err, client.ErrVMNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading FFXF VM", err.Error())
		return
	}

	setInstanceModelFromVM(&state, vm.Data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *InstanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan InstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var state InstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	billingChanged := !plan.Billing.IsNull() && !plan.Billing.IsUnknown() &&
		(state.Billing.IsNull() || state.Billing.IsUnknown() || !plan.Billing.Equal(state.Billing))
	billingCouponChanged := !plan.BillingCoupon.IsUnknown() && !plan.BillingCoupon.Equal(state.BillingCoupon)
	if billingCouponChanged && !billingChanged {
		resp.Diagnostics.AddError("VM billing coupon requires a billing change", "A promo code can only be applied when changing the billing period. Change billing in the same apply or restore the existing billing_coupon configuration.")
		return
	}
	if billingChanged {
		var coupon *string
		if billingCouponChanged && !plan.BillingCoupon.IsNull() {
			value := plan.BillingCoupon.ValueString()
			coupon = &value
		}
		result, err := r.client.ChangeVMBilling(ctx, state.ID.ValueInt64(), plan.Billing.ValueString(), coupon, uuid.NewString())
		if err != nil {
			resp.Diagnostics.AddError("Error changing FFXF VM billing", err.Error())
			return
		}
		state.Billing = plan.Billing
		state.BillingCoupon = plan.BillingCoupon
		if !result.Data.Paid && result.Data.Invoice != nil {
			resp.Diagnostics.AddWarning("FFXF VM billing change awaiting payment", fmt.Sprintf("Pay invoice %d at %s before the new billing period starts.", result.Data.Invoice.ID, result.Data.Invoice.URL))
		}
	}

	if !plan.ExtraDiskGB.IsNull() && !plan.ExtraDiskGB.IsUnknown() {
		target := plan.ExtraDiskGB.ValueInt64()
		current := state.ExtraDiskGB.ValueInt64()
		if state.ExtraDiskGB.IsNull() || state.ExtraDiskGB.IsUnknown() {
			vm, err := r.client.GetVM(ctx, state.ID.ValueInt64())
			if err != nil {
				resp.Diagnostics.AddError("Error reading FFXF VM disk", err.Error())
				return
			}
			if vm.Data.Specs == nil {
				resp.Diagnostics.AddError("Missing FFXF VM disk information", "The API did not return disk specifications; refusing to guess the current size.")
				return
			}
			current = vm.Data.Specs.ExtraDiskGB
		}
		if target < current || target < 0 {
			resp.Diagnostics.AddError("Cannot shrink FFXF VM disk", fmt.Sprintf("The requested extra disk size (%d GB) is smaller than the current size (%d GB).", target, current))
			return
		}
		if target > current {
			result, err := r.client.GrowVMDisk(ctx, state.ID.ValueInt64(), target, uuid.NewString())
			if err != nil {
				resp.Diagnostics.AddError("Error growing FFXF VM disk", err.Error())
				return
			}
			if result.Data.Invoice != nil {
				resp.Diagnostics.AddError("FFXF VM disk growth awaiting payment", fmt.Sprintf("Pay invoice %d at %s before applying again. The disk has not yet been grown.", result.Data.Invoice.ID, result.Data.Invoice.URL))
				return
			}
			state.ExtraDiskGB = plan.ExtraDiskGB
			setInstanceDiskComputed(&state, result.Data.VM.Specs)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		}
	}
	if !plan.Hostname.Equal(state.Hostname) {
		vm, err := r.client.UpdateVM(ctx, state.ID.ValueInt64(), plan.Hostname.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error updating FFXF VM", err.Error())
			return
		}
		setInstanceModelFromVM(&state, vm.Data)
	}
	state.ExtraDiskGB = plan.ExtraDiskGB
	state.VMAreaDestroyWhen = plan.VMAreaDestroyWhen
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func setInstanceModelFromVM(state *InstanceResourceModel, vm client.VM) {
	state.ID = types.Int64Value(int64(vm.ID))
	state.Hostname = types.StringValue(vm.Hostname)
	state.Plan = types.StringValue(vm.Plan)
	state.Region = types.StringValue(vm.Region)
	state.Image = types.StringValue(vm.Image)
	if vm.IPv4 == nil {
		state.IPv4 = types.StringNull()
	} else {
		state.IPv4 = types.StringValue(*vm.IPv4)
	}
	if vm.Billing.PendingInvoice != nil && vm.Billing.PendingInvoice.Mode != "" {
		state.Billing = types.StringValue(vm.Billing.PendingInvoice.Mode)
	} else if vm.Billing.Mode != "" {
		state.Billing = types.StringValue(vm.Billing.Mode)
	}
	setInstanceDiskComputed(state, vm.Specs)
	if !state.ExtraDiskGB.IsNull() && vm.Specs != nil {
		state.ExtraDiskGB = types.Int64Value(vm.Specs.ExtraDiskGB)
	}
}

func setInstanceDiskComputed(state *InstanceResourceModel, specs *client.VMSpecs) {
	if specs == nil {
		state.DiskGB = types.Int64Null()
		state.DiskResize = types.StringNull()
		return
	}
	state.DiskGB = types.Int64Value(specs.DiskGB)
	state.DiskResize = nullableString(specs.DiskResize)
}

func (r *InstanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state InstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	when := state.VMAreaDestroyWhen.ValueString()
	if when == "" {
		when = "now"
	}
	actionID, err := r.client.VMAreaDeleteVMWithAction(ctx, int(state.ID.ValueInt64()), state.Hostname.ValueString(), when)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting VM", err.Error())
		return
	}
	if actionID != 0 {
		if err := r.client.WaitForAction(ctx, actionID); err != nil {
			resp.Diagnostics.AddError("Error waiting for VM deletion", err.Error())
		}
	}
}

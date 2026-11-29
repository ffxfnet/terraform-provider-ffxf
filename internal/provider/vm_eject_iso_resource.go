package provider

import (
	"context"

	"github.com/ffxfnet/terraform-provider-ffxf/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &VMAreaEjectISOResource{}

type VMAreaEjectISOResource struct {
	client *client.Client
}

type VMAreaEjectISOModel struct {
	VMID    types.Int64  `tfsdk:"vm_id"`
	Trigger types.String `tfsdk:"trigger"`
}

func NewVMAreaEjectISOResource() resource.Resource { return &VMAreaEjectISOResource{} }

func (r *VMAreaEjectISOResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vm_eject_iso"
}

func (r *VMAreaEjectISOResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Ejects the netboot.xyz ISO as a one-time action when created, without rebooting the VM. The API succeeds without changes when the ISO is absent. Changing the trigger or VM ID replaces the resource and runs the action again. Reads do not detect a remounted ISO; deleting the resource does not remount it. Create this resource only after completing the OS installation.",
		Attributes: map[string]schema.Attribute{
			"vm_id": schema.Int64Attribute{
				Required: true, Description: "Numeric ID of the virtual machine.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"trigger": schema.StringAttribute{
				Required: true, Description: "Explicit action trigger. Changing this value ejects the ISO again via resource replacement.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *VMAreaEjectISOResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		r.client = req.ProviderData.(*client.Client)
	}
}

func (r *VMAreaEjectISOResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model VMAreaEjectISOModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	action, err := r.client.VMAreaPowerAction(ctx, model.VMID.ValueInt64(), "eject_iso")
	if err != nil {
		resp.Diagnostics.AddError("Unable to eject FFXF VM ISO", err.Error())
		return
	}
	if action.Data.Action.ID != 0 {
		if err := r.client.WaitForAction(ctx, action.Data.Action.ID); err != nil {
			resp.Diagnostics.AddError("Unable to wait for FFXF VM ISO ejection", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *VMAreaEjectISOResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model VMAreaEjectISOModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	}
}

func (r *VMAreaEjectISOResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unsupported VM ISO ejection update", "Changing ejection inputs requires replacement.")
}

func (r *VMAreaEjectISOResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

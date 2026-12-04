package audittrail

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	audittrailSDK "github.com/scaleway/scaleway-sdk-go/api/audit_trail/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity/framework"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/trail_resource.md
var trailResourceDescription string

var (
	_ resource.Resource                = (*TrailResource)(nil)
	_ resource.ResourceWithConfigure   = (*TrailResource)(nil)
	_ resource.ResourceWithImportState = (*TrailResource)(nil)
	_ resource.ResourceWithIdentity    = (*TrailResource)(nil)
)

func NewTrailResource() resource.Resource {
	return &TrailResource{}
}

type TrailResource struct {
	auditTrailAPI *audittrailSDK.API
	meta          *meta.Meta
}

type trailResourceModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Region         types.String `tfsdk:"region"`
	Cockpit        types.Object `tfsdk:"cockpit"`
}

type trailCockpitModel struct {
	TargetProjectID types.String `tfsdk:"target_project_id"`
}

type trailResourceIdentityModel = framework.RegionalIdentity

func getTrailCockpitAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"target_project_id": types.StringType,
	}
}

func (r *TrailResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_trail_trail"
}

func (r *TrailResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: trailResourceDescription,
		Description:         trailResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the trail, in the `{region}/{organization_id}` format.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"organization_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The organization ID the trail belongs to. If not set, the default organization ID will be used.",
				Validators: []validator.String{
					verify.IsStringUUID(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"region": regional.SchemaAttributeComputed(),
			"cockpit": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "The Cockpit destination of the Audit Trail events. When the block is set, Audit Trail events are pushed to Cockpit in the targeted project. When the block is removed, Audit Trail forwarding is disabled.",
				Attributes: map[string]schema.Attribute{
					"target_project_id": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "The ID of the target project to which Audit Trail events are forwarded.",
						Validators: []validator.String{
							verify.IsStringUUID(),
						},
					},
				},
			},
		},
	}
}

func (r *TrailResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = framework.DefaultRegional()
}

func (r *TrailResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	m, ok := req.ProviderData.(*meta.Meta)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *meta.Meta, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.meta = m
	r.auditTrailAPI = audittrailSDK.NewAPI(m.ScwClient())
}

func flattenTrailCockpit(cockpit *audittrailSDK.TrailCockpit, diags *diag.Diagnostics) types.Object {
	if cockpit == nil {
		return types.ObjectNull(getTrailCockpitAttrTypes())
	}

	cockpitValue, d := types.ObjectValue(getTrailCockpitAttrTypes(), map[string]attr.Value{
		"target_project_id": types.StringValue(cockpit.TargetProjectID),
	})
	diags.Append(d...)

	return cockpitValue
}

func flattenTrail(trail *audittrailSDK.Trail, region scw.Region, diags *diag.Diagnostics) trailResourceModel {
	return trailResourceModel{
		ID:             types.StringValue(regional.NewIDString(region, trail.OrganizationID)),
		OrganizationID: types.StringValue(trail.OrganizationID),
		Region:         types.StringValue(region.String()),
		Cockpit:        flattenTrailCockpit(trail.Cockpit, diags),
	}
}

func expandTrailCockpit(ctx context.Context, cockpit types.Object, diags *diag.Diagnostics) *audittrailSDK.TrailCockpit {
	if cockpit.IsNull() || cockpit.IsUnknown() {
		return nil
	}

	var model trailCockpitModel
	diags.Append(cockpit.As(ctx, &model, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return nil
	}

	if model.TargetProjectID.IsNull() || model.TargetProjectID.IsUnknown() {
		return nil
	}

	return &audittrailSDK.TrailCockpit{
		TargetProjectID: model.TargetProjectID.ValueString(),
	}
}

func (r *TrailResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data trailResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	state := r.updateTrail(ctx, "creating", data, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, framework.SetRegionalIdentity(scw.Region(state.Region.ValueString()), state.OrganizationID.ValueString()))...)
}

func (r *TrailResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var (
		state    trailResourceModel
		identity trailResourceIdentityModel
	)

	resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)
	identityAvailable := !resp.Diagnostics.HasError() && !identity.ID.IsNull() && !identity.ID.IsUnknown()

	if !identityAvailable && resp.Diagnostics.HasError() {
		resp.Diagnostics = nil
	}

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var (
		region         scw.Region
		organizationID string
		err            error
	)

	if identityAvailable {
		region, organizationID = framework.ResolveRegionalIdentity(identity)
	} else {
		region, organizationID, err = regional.ParseID(state.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Unexpected error when parsing Audit Trail trail ID",
				fmt.Sprintf("Unable to parse Audit Trail trail ID, got error: %s", err),
			)

			return
		}
	}

	trail, err := r.auditTrailAPI.GetTrail(&audittrailSDK.GetTrailRequest{
		Region:         region,
		OrganizationID: organizationID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			resp.State.RemoveResource(ctx)

			return
		}

		resp.Diagnostics.AddError(
			"Unexpected error when reading Audit Trail trail",
			fmt.Sprintf("Unable to read Audit Trail trail, got error: %s", err),
		)

		return
	}

	state = flattenTrail(trail, region, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, framework.SetRegionalIdentity(region, organizationID))...)
}

func (r *TrailResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data trailResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	state := r.updateTrail(ctx, "updating", data, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, framework.SetRegionalIdentity(scw.Region(state.Region.ValueString()), state.OrganizationID.ValueString()))...)
}

func (r *TrailResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data trailResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	region, organizationID, ok := r.resolveRegionAndOrganizationID(data, &resp.Diagnostics)
	if !ok {
		return
	}

	_, err := r.auditTrailAPI.UpdateTrail(&audittrailSDK.UpdateTrailRequest{
		Region:         region,
		OrganizationID: organizationID,
		Cockpit:        nil,
	}, scw.WithContext(ctx))

	if err != nil && !httperrors.Is404(err) {
		resp.Diagnostics.AddError(
			"Unexpected error when deleting Audit Trail trail",
			fmt.Sprintf("Unable to delete Audit Trail trail, got error: %s", err),
		)
	}
}

func (r *TrailResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("id"), path.Root("id"), req, resp)
}

func (r *TrailResource) resolveRegionAndOrganizationID(data trailResourceModel, diags *diag.Diagnostics) (scw.Region, string, bool) {
	organizationID := data.OrganizationID.ValueString()
	if organizationID == "" {
		defaultOrgID, exists := r.meta.ScwClient().GetDefaultOrganizationID()
		if !exists {
			diags.AddAttributeError(
				path.Root("organization_id"),
				"Organization ID is required",
				"Either set organization_id or configure a default organization",
			)

			return "", "", false
		}

		organizationID = defaultOrgID
	}

	region, err := meta.ExtractFrameworkRegion(data.Region, r.meta.ScwClient())
	if err != nil {
		diags.AddError("Failed to resolve region", err.Error())

		return "", "", false
	}

	return region, organizationID, true
}

func (r *TrailResource) updateTrail(ctx context.Context, operation string, data trailResourceModel, diags *diag.Diagnostics) trailResourceModel {
	region, organizationID, ok := r.resolveRegionAndOrganizationID(data, diags)
	if !ok {
		return trailResourceModel{}
	}

	trail, err := r.auditTrailAPI.UpdateTrail(&audittrailSDK.UpdateTrailRequest{
		Region:         region,
		OrganizationID: organizationID,
		Cockpit:        expandTrailCockpit(ctx, data.Cockpit, diags),
	}, scw.WithContext(ctx))

	if diags.HasError() {
		return trailResourceModel{}
	}

	if err != nil {
		diags.AddError(
			fmt.Sprintf("Unexpected error when %s Audit Trail trail", operation),
			fmt.Sprintf("Unable to %s Audit Trail trail, got error: %s", operation, err),
		)

		return trailResourceModel{}
	}

	return flattenTrail(trail, region, diags)
}

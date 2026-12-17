package audittrail

import (
	"context"
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	audittrailSDK "github.com/scaleway/scaleway-sdk-go/api/audit_trail/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/scaleway-sdk-go/validation"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity/framework"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	scwtypes "github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

var (
	_ resource.Resource                = (*ExportJobResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExportJobResource)(nil)
	_ resource.ResourceWithImportState = (*ExportJobResource)(nil)
	_ resource.ResourceWithIdentity    = (*ExportJobResource)(nil)
)

func NewExportJobResource() resource.Resource {
	return &ExportJobResource{}
}

type ExportJobResource struct {
	api  *audittrailSDK.API
	meta *meta.Meta
}

type exportJobResourceModel struct {
	ID             types.String `tfsdk:"id"`
	Region         types.String `tfsdk:"region"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	S3             types.Object `tfsdk:"s3"`
	Tags           types.List   `tfsdk:"tags"`
	Srn            types.String `tfsdk:"srn"`
	CreatedAt      types.String `tfsdk:"created_at"`
	LastRunAt      types.String `tfsdk:"last_run_at"`
	LastStatus     types.Object `tfsdk:"last_status"`
}

type exportJobS3Model struct {
	Bucket    types.String `tfsdk:"bucket"`
	Region    types.String `tfsdk:"region"`
	Prefix    types.String `tfsdk:"prefix"`
	ProjectID types.String `tfsdk:"project_id"`
}

// exportJobResourceIdentityModel carries the Organization ID: the API has no Get endpoint,
// so the export job can only be found by listing the jobs of its Organization
type exportJobResourceIdentityModel struct {
	ID             types.String `tfsdk:"id"`
	Region         types.String `tfsdk:"region"`
	OrganizationID types.String `tfsdk:"organization_id"`
}

func newExportJobIdentity(region scw.Region, orgID, id string) exportJobResourceIdentityModel {
	return exportJobResourceIdentityModel{
		ID:             types.StringValue(id),
		Region:         types.StringValue(region.String()),
		OrganizationID: types.StringValue(orgID),
	}
}

var (
	exportJobS3AttrTypes = map[string]attr.Type{
		"bucket":     types.StringType,
		"region":     types.StringType,
		"prefix":     types.StringType,
		"project_id": types.StringType,
	}
	exportJobLastStatusAttrTypes = map[string]attr.Type{
		"code":    types.StringType,
		"message": types.StringType,
	}
)

// exportJobPrefixRegex is the constraint the Audit Trail API applies to s3.prefix
var exportJobPrefixRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)*$`)

//go:embed descriptions/export_job_resource.md
var exportJobResourceDescription string

func (r *ExportJobResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_trail_export_job"
}

func (r *ExportJobResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: exportJobResourceDescription,
		Description:         exportJobResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the export job, in the `{region}/{id}` format.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"region": regional.SchemaAttributeComputed("The region of the export job. Defaults to the region configured on the provider."),
			"organization_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The ID of the Organization whose Audit Trail events are exported. Defaults to the Organization configured on the provider.",
				Validators: []validator.String{
					verify.IsStringUUID(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The name of the export job.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"s3": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "The Object Storage bucket the Audit Trail events are exported to.",
				Attributes: map[string]schema.Attribute{
					"bucket": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "The name of the bucket.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"region": regional.SchemaAttributeComputed("The region of the bucket. Defaults to the region of the export job."),
					"prefix": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "The prefix of the exported objects in the bucket. Segments of letters, digits, `.`, `_` and `-`, separated by `/`, without leading or trailing `/`.",
						Validators: []validator.String{
							stringvalidator.RegexMatches(
								exportJobPrefixRegex,
								"must be segments of letters, digits, `.`, `_` and `-`, separated by `/`, without leading or trailing `/`",
							),
						},
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"project_id": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "The ID of the Project the bucket belongs to.",
						Validators: []validator.String{
							verify.IsStringUUID(),
						},
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
							stringplanmodifier.RequiresReplace(),
						},
					},
				},
			},
			"tags": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "The tags of the export job. Omit the attribute rather than setting an empty list.",
				Validators: []validator.List{
					// An import reads no tags as null: an empty list would then plan a replacement
					listvalidator.SizeAtLeast(1),
				},
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
				},
			},
			"srn": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The Scaleway Resource Name (SRN) of the export job.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The date and time of the export job creation (RFC 3339 format).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_run_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The date and time of the last run of the export job (RFC 3339 format).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_status": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The status of the last run of the export job.",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"code": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "The status code of the last run (`success`, `failure` or `unknown_code`).",
					},
					"message": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "The status message of the last run.",
					},
				},
			},
		},
	}
}

func (r *ExportJobResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "The ID of the export job (UUID format)",
			},
			"region": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "The region of the export job",
			},
			"organization_id": identityschema.StringAttribute{
				OptionalForImport: true,
				Description:       "The ID of the Organization of the export job (UUID format). Defaults to the provider's Organization ID.",
			},
		},
	}
}

func (r *ExportJobResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.api = audittrailSDK.NewAPI(m.ScwClient())
}

func (r *ExportJobResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan exportJobResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	region, err := meta.ExtractFrameworkRegion(plan.Region, r.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("region"), "Failed to resolve region", err.Error())

		return
	}

	orgID, diags := r.resolveOrganizationID(plan.OrganizationID)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	var s3 exportJobS3Model
	resp.Diagnostics.Append(plan.S3.As(ctx, &s3, basetypes.ObjectAsOptions{})...)

	if resp.Diagnostics.HasError() {
		return
	}

	tags := scwtypes.ExpandStringList(ctx, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	s3Region := region
	if v := s3.Region.ValueString(); v != "" {
		s3Region = scw.Region(v)
	}

	createReq := &audittrailSDK.CreateExportJobRequest{
		Region:         region,
		OrganizationID: orgID,
		Name:           plan.Name.ValueString(),
		S3: &audittrailSDK.ExportJobS3{
			Bucket: s3.Bucket.ValueString(),
			Region: s3Region,
			Prefix: s3.Prefix.ValueStringPointer(),
		},
		Tags: tags,
	}

	if !s3.ProjectID.IsNull() && !s3.ProjectID.IsUnknown() {
		createReq.S3.ProjectID = s3.ProjectID.ValueStringPointer()
	}

	job, err := r.api.CreateExportJob(createReq, scw.WithContext(ctx))
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating Audit Trail export job",
			fmt.Sprintf("creating export job %q: %s", plan.Name.ValueString(), err),
		)

		return
	}

	state := flattenExportJob(ctx, req, job, region, orgID, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, newExportJobIdentity(region, state.OrganizationID.ValueString(), job.ID))...)
}

func (r *ExportJobResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var (
		state    exportJobResourceModel
		identity exportJobResourceIdentityModel
	)

	// An identity missing or unreadable (state written before identities) falls back to the ID
	identityDiags := req.Identity.Get(ctx, &identity)
	identityAvailable := !identityDiags.HasError() && !identity.ID.IsNull() && !identity.ID.IsUnknown()

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var (
		region scw.Region
		id     string
		err    error
	)

	if identityAvailable {
		region, id = framework.ResolveRegionalIdentity(framework.RegionalIdentity{ID: identity.ID, Region: identity.Region})
	} else {
		region, id, err = regional.ParseID(state.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading Audit Trail export job",
				fmt.Sprintf("parsing export job ID (%s): %s", state.ID.ValueString(), err),
			)

			return
		}
	}

	// ImportState copies the identity's Organization into the state
	orgID, diags := r.resolveOrganizationID(state.OrganizationID)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	job, err := findExportJob(ctx, r.api, region, orgID, id, state.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading Audit Trail export job",
			fmt.Sprintf("listing export jobs of Organization %s: %s", orgID, err),
		)

		return
	}

	if job == nil {
		resp.State.RemoveResource(ctx)

		return
	}

	newState := flattenExportJob(ctx, req, job, region, orgID, state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, newExportJobIdentity(region, newState.OrganizationID.ValueString(), job.ID))...)
}

func (r *ExportJobResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Update not supported",
		"Audit Trail export jobs cannot be updated: every argument change replaces the export job. Please report this issue to the provider developers.",
	)
}

func (r *ExportJobResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state exportJobResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	region, id, err := regional.ParseID(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting Audit Trail export job",
			fmt.Sprintf("parsing export job ID (%s): %s", state.ID.ValueString(), err),
		)

		return
	}

	err = r.api.DeleteExportJob(&audittrailSDK.DeleteExportJobRequest{
		Region:      region,
		ExportJobID: id,
	}, scw.WithContext(ctx))
	if err != nil && !httperrors.Is404(err) {
		resp.Diagnostics.AddError(
			"Error deleting Audit Trail export job",
			fmt.Sprintf("deleting export job (%s): %s", id, err),
		)
	}
}

func (r *ExportJobResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var (
		region scw.Region
		id     string
		orgID  string
	)

	if req.ID == "" {
		var identity exportJobResourceIdentityModel

		resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)

		if resp.Diagnostics.HasError() {
			return
		}

		region, id = framework.ResolveRegionalIdentity(framework.RegionalIdentity{ID: identity.ID, Region: identity.Region})
		orgID = identity.OrganizationID.ValueString()
	} else {
		var err error

		region, id, orgID, err = parseExportJobImportID(req.ID)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Audit Trail export job import ID must be {region}/{id} or {region}/{organization_id}/{id}, got %q: %s", req.ID, err),
			)

			return
		}
	}

	// Without an Organization, Read looks the export job up in the provider's default one
	orgValue := types.StringNull()

	if orgID != "" {
		if !validation.IsUUID(orgID) {
			resp.Diagnostics.AddError("Invalid import", fmt.Sprintf("invalid organization ID %q", orgID))

			return
		}

		orgValue = types.StringValue(orgID)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_id"), orgValue)...)
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), regional.NewIDString(region, id))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("region"), region.String())...)
	resp.Diagnostics.Append(resp.Identity.Set(ctx, exportJobResourceIdentityModel{
		ID:             types.StringValue(id),
		Region:         types.StringValue(region.String()),
		OrganizationID: orgValue,
	})...)
}

// parseExportJobImportID parses {region}/{id} or {region}/{organization_id}/{id}
func parseExportJobImportID(importID string) (region scw.Region, id, orgID string, err error) {
	if parts := strings.Split(importID, "/"); len(parts) == 3 {
		orgID = parts[1]
		importID = parts[0] + "/" + parts[2]
	}

	region, id, err = regional.ParseID(importID)

	return region, id, orgID, err
}

// resolveOrganizationID returns the configured Organization ID, or the provider's default one
func (r *ExportJobResource) resolveOrganizationID(attr types.String) (string, diag.Diagnostics) {
	if v := attr.ValueString(); v != "" {
		return v, nil
	}

	orgID, exists := r.meta.ScwClient().GetDefaultOrganizationID()
	if !exists {
		return "", diag.Diagnostics{diag.NewAttributeErrorDiagnostic(
			path.Root("organization_id"),
			"Organization ID is required",
			"Either set organization_id or configure a default organization on the provider",
		)}
	}

	return orgID, nil
}

// findExportJob looks the export job up by ID, as the API has no Get endpoint.
// A nil job means the export job does not exist anymore.
func findExportJob(ctx context.Context, api *audittrailSDK.API, region scw.Region, orgID, id, name string) (*audittrailSDK.ExportJob, error) {
	listReq := &audittrailSDK.ListExportJobsRequest{
		Region:         region,
		OrganizationID: orgID,
	}

	if name != "" {
		listReq.Name = &name
	}

	res, err := api.ListExportJobs(listReq, scw.WithContext(ctx), scw.WithAllPages())
	if err != nil {
		if httperrors.Is404(err) {
			return nil, nil
		}

		return nil, err
	}

	for _, job := range res.ExportJobs {
		if job != nil && job.ID == id {
			return job, nil
		}
	}

	return nil, nil
}

// flattenExportJob converts an export job to the resource model.
// current carries the values the API does not return as configured (unset optional fields).
func flattenExportJob(ctx context.Context, reference any, job *audittrailSDK.ExportJob, region scw.Region, orgID string, current exportJobResourceModel, diags *diag.Diagnostics) exportJobResourceModel {
	if job.Region != "" {
		region = job.Region
	}

	if job.OrganizationID != "" {
		orgID = job.OrganizationID
	}

	state := exportJobResourceModel{
		ID:             types.StringValue(regional.NewIDString(region, job.ID)),
		Region:         types.StringValue(region.String()),
		OrganizationID: types.StringValue(orgID),
		Name:           types.StringValue(job.Name),
		Srn:            types.StringValue(job.Srn),
	}

	if job.CreatedAt != nil {
		state.CreatedAt = types.StringValue(job.CreatedAt.Format(time.RFC3339))
	}

	if job.LastRunAt != nil {
		state.LastRunAt = types.StringValue(job.LastRunAt.Format(time.RFC3339))
	}

	tags, d := scwtypes.FlattenStringList(ctx, "tags", job.Tags, reference)
	diags.Append(d...)

	state.Tags = tags

	s3Value := types.ObjectNull(exportJobS3AttrTypes)

	if job.S3 != nil {
		prefix := types.StringNull()
		if job.S3.Prefix != nil && *job.S3.Prefix != "" {
			prefix = types.StringValue(*job.S3.Prefix)
		}

		// Keep the known values when the API does not echo them back
		currentS3 := current.S3.Attributes()

		projectID := types.StringNull()
		if job.S3.ProjectID != nil && *job.S3.ProjectID != "" {
			projectID = types.StringValue(*job.S3.ProjectID)
		} else if v, ok := currentS3["project_id"].(types.String); ok && !v.IsUnknown() {
			projectID = v
		}

		s3Region := types.StringValue(job.S3.Region.String())
		if job.S3.Region == "" {
			s3Region = types.StringValue(region.String())
			if v, ok := currentS3["region"].(types.String); ok && !v.IsNull() && !v.IsUnknown() {
				s3Region = v
			}
		}

		var d diag.Diagnostics

		s3Value, d = types.ObjectValue(exportJobS3AttrTypes, map[string]attr.Value{
			"bucket":     types.StringValue(job.S3.Bucket),
			"region":     s3Region,
			"prefix":     prefix,
			"project_id": projectID,
		})
		diags.Append(d...)
	}

	state.S3 = s3Value

	lastStatus := types.ObjectNull(exportJobLastStatusAttrTypes)

	if job.LastStatus != nil {
		var d diag.Diagnostics

		lastStatus, d = types.ObjectValue(exportJobLastStatusAttrTypes, map[string]attr.Value{
			"code":    types.StringValue(job.LastStatus.Code.String()),
			"message": types.StringPointerValue(job.LastStatus.Message),
		})
		diags.Append(d...)
	}

	state.LastStatus = lastStatus

	return state
}

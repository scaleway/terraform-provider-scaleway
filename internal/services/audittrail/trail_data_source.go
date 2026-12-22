package audittrail

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	audittrailSDK "github.com/scaleway/scaleway-sdk-go/api/audit_trail/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/trail_data_source.md
var trailDataSourceDescription string

var (
	_ datasource.DataSource              = (*TrailDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TrailDataSource)(nil)
)

func NewTrailDataSource() datasource.DataSource {
	return &TrailDataSource{}
}

type TrailDataSource struct {
	auditTrailAPI *audittrailSDK.API
	meta          *meta.Meta
}

func (d *TrailDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_audit_trail_trail"
}

func (d *TrailDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: trailDataSourceDescription,
		Description:         trailDataSourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the trail, in the `{region}/{organization_id}` format.",
			},
			"organization_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The organization ID. If not provided, the default organization configured in the provider is used.",
				Validators: []validator.String{
					verify.IsStringUUID(),
				},
			},
			"region": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "The region used to access the API. The trail is an organization-level resource and is not scoped to a region. Defaults to the region specified in the provider configuration.",
			},
			"cockpit": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The Cockpit destination of the Audit Trail events.",
				Attributes: map[string]schema.Attribute{
					"target_project_id": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "The ID of the target project to which Audit Trail events are forwarded.",
					},
				},
			},
		},
	}
}

func (d *TrailDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	m, ok := req.ProviderData.(*meta.Meta)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *meta.Meta, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	d.meta = m
	d.auditTrailAPI = audittrailSDK.NewAPI(m.ScwClient())
}

func (d *TrailDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data trailResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var (
		region         scw.Region
		organizationID string
		err            error
	)

	organizationID, err = meta.ExtractFrameworkOrganizationID(data.OrganizationID, d.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			path.Root("organization_id"),
			"Organization ID is required",
			"Either set organization_id or configure a default organization",
		)

		return
	}

	region, err = meta.ExtractFrameworkRegion(data.Region, d.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve region", err.Error())

		return
	}

	trail, err := d.auditTrailAPI.GetTrail(&audittrailSDK.GetTrailRequest{
		Region:         region,
		OrganizationID: organizationID,
	}, scw.WithContext(ctx))
	if err != nil {
		resp.Diagnostics.AddError(
			"Unexpected error when reading Audit Trail trail",
			fmt.Sprintf("Unable to read Audit Trail trail, got error: %s", err),
		)

		return
	}

	state := flattenTrail(trail, region, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

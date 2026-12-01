package object

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
)

//go:embed descriptions/object_bucket_acl_data_source.md
var bucketACLDataSourceDescription string

var (
	_ datasource.DataSource              = (*BucketACLDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BucketACLDataSource)(nil)
)

func NewBucketACLDataSource() datasource.DataSource {
	return &BucketACLDataSource{}
}

type BucketACLDataSource struct {
	meta *meta.Meta
}

type bucketACLDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Bucket              types.String `tfsdk:"bucket"`
	Region              types.String `tfsdk:"region"`
	ProjectID           types.String `tfsdk:"project_id"`
	ExpectedBucketOwner types.String `tfsdk:"expected_bucket_owner"`
	AccessControlPolicy types.List   `tfsdk:"access_control_policy"`
}

func (d *BucketACLDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_bucket_acl"
}

func (d *BucketACLDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: bucketACLDataSourceDescription,
		Description:         bucketACLDataSourceDescription, // Required for "TestProviderDataSourceDescriptionsAreNotEmpty"
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The regional ID of the bucket ACL, in the `{region}/{bucket}` format.",
			},
			"bucket": schema.StringAttribute{
				Required:    true,
				Description: "The bucket's name or regional ID.",
			},
			"region": regional.SchemaAttributeComputed("The region the resource is attached to"),
			"project_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The project ID the bucket belongs to.",
			},
			"expected_bucket_owner": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID as owner.",
			},
			"access_control_policy": schema.ListNestedAttribute{
				Computed:    true,
				Description: "A configuration block that sets the ACL permissions for an object per grantee.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"grant": schema.SetNestedAttribute{
							Computed:    true,
							Description: "Grant",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"grantee": schema.ListNestedAttribute{
										Computed:    true,
										Description: "Configuration block for the project being granted permissions.",
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"display_name": schema.StringAttribute{
													Computed:    true,
													Description: "Display name of the grantee to grant access to.",
												},
												"uri": schema.StringAttribute{
													Computed:    true,
													Description: "The uri of the grantee if the permissions are granted to a predefined group.",
												},
												"id": schema.StringAttribute{
													Computed:    true,
													Description: "The project ID owner of the grantee.",
												},
												"type": schema.StringAttribute{
													Computed:    true,
													Description: "Type of grantee. Valid values: `CanonicalUser`, `Group`",
												},
											},
										},
									},
									"permission": schema.StringAttribute{
										Computed:    true,
										Description: "Logging permissions assigned to the grantee for the bucket.",
									},
								},
							},
						},
						"owner": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Configuration block of the bucket project owner's display organization ID.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"display_name": schema.StringAttribute{
										Computed:    true,
										Description: "The project ID of the grantee.",
									},
									"id": schema.StringAttribute{
										Computed:    true,
										Description: "The display ID of the project.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *BucketACLDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
}

func (d *BucketACLDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config bucketACLDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	region, err := meta.ExtractFrameworkRegion(config.Region, d.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve region", err.Error())

		return
	}

	projectID, err := meta.ExtractFrameworkProjectID(config.ProjectID, d.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve project ID", err.Error())

		return
	}

	regionalID := regional.ExpandID(config.Bucket.ValueString())
	bucket := regionalID.ID
	bucketRegion := regionalID.Region

	if bucketRegion != "" && bucketRegion != region {
		region = bucketRegion
	}

	s3Client, err := NewS3ClientFromMetaWithProjectID(ctx, d.meta, region.String(), projectID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create S3 client", err.Error())

		return
	}

	input := &s3.GetBucketAclInput{
		Bucket: aws.String(bucket),
	}

	if !config.ExpectedBucketOwner.IsNull() && config.ExpectedBucketOwner.ValueString() != "" {
		input.ExpectedBucketOwner = aws.String(config.ExpectedBucketOwner.ValueString())
	}

	tflog.Debug(ctx, "[DEBUG] SCW bucket ACL, read for bucket: "+bucket)

	output, err := s3Client.GetBucketAcl(ctx, input)
	if err != nil {
		if IsS3Err(err, ErrCodeNoSuchBucket, "") {
			resp.Diagnostics.AddError(
				"couldn't read bucket ACL",
				fmt.Sprintf("bucket %s doesn't exist", bucket),
			)

			return
		}

		resp.Diagnostics.AddError(
			"couldn't read bucket ACL",
			fmt.Errorf("couldn't read bucket %s ACL: %w", bucket, err).Error(),
		)

		return
	}

	accessControlPolicy, diags := flattenBucketACLAccessControlPolicy(ctx, output)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	config.ID = types.StringValue(regional.NewIDString(region, bucket))
	config.Bucket = types.StringValue(regional.NewIDString(region, bucket))
	config.Region = types.StringValue(region.String())
	config.AccessControlPolicy = accessControlPolicy

	if output.Owner != nil && output.Owner.ID != nil {
		config.ProjectID = types.StringValue(aws.ToString(NormalizeOwnerID(output.Owner.ID)))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

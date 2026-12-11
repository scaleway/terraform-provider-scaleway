package object

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
)

//go:embed descriptions/object_bucket_policy_statement_data_source.md
var bucketPolicyStatementDataSourceDescription string

var (
	_ datasource.DataSource              = (*BucketPolicyStatementDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BucketPolicyStatementDataSource)(nil)
)

func NewBucketPolicyStatementDataSource() datasource.DataSource {
	return &BucketPolicyStatementDataSource{}
}

type BucketPolicyStatementDataSource struct {
	meta *meta.Meta
}

type bucketPolicyStatementDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	Bucket    types.String `tfsdk:"bucket"`
	Sid       types.String `tfsdk:"sid"`
	Statement types.String `tfsdk:"statement"`
	Region    types.String `tfsdk:"region"`
	ProjectID types.String `tfsdk:"project_id"`
}

func (d *BucketPolicyStatementDataSource) Metadata(
	_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_object_bucket_policy_statement"
}

func (d *BucketPolicyStatementDataSource) Schema(
	_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: bucketPolicyStatementDataSourceDescription,
		Description:         bucketPolicyStatementDataSourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The regional ID of the statement, in the `{region}/{bucket}/{sid}` format.",
			},
			"bucket": schema.StringAttribute{
				Required:    true,
				Description: "The bucket's name or regional ID.",
			},
			"sid": schema.StringAttribute{
				Required:    true,
				Description: "The statement Sid to retrieve from the bucket policy.",
			},
			"statement": schema.StringAttribute{
				Computed:    true,
				Description: "The policy statement document, as a JSON formatted string.",
			},
			"region": regional.SchemaAttributeComputed("The region you want to attach the resource to"),
			"project_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The project ID the bucket belongs to.",
			},
		},
	}
}

func (d *BucketPolicyStatementDataSource) Configure(
	_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse,
) {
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

func (d *BucketPolicyStatementDataSource) Read(
	ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse,
) {
	var config bucketPolicyStatementDataSourceModel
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

	if regionalID.Region != "" && regionalID.Region != region {
		region = regionalID.Region
	}

	s3Client, err := NewS3ClientFromMetaWithProjectID(ctx, d.meta, region.String(), projectID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create S3 client", err.Error())

		return
	}

	tflog.Debug(ctx, fmt.Sprintf("SCW bucket policy statement, read for bucket: %s, sid: %s", bucket, config.Sid.ValueString()))

	doc, err := getBucketPolicyDocument(ctx, s3Client, bucket)
	if err != nil {
		if IsS3Err(err, ErrCodeNoSuchBucketPolicy, "") || IsS3Err(err, ErrCodeNoSuchBucket, "") {
			resp.Diagnostics.AddError(
				"Bucket policy not found",
				fmt.Sprintf("bucket %q doesn't exist or has no policy", bucket),
			)

			return
		}

		resp.Diagnostics.AddError("Failed to read bucket policy", err.Error())

		return
	}

	sid := config.Sid.ValueString()

	statement, found := doc.findStatement(sid)
	if !found {
		resp.Diagnostics.AddError(
			"Bucket policy statement not found",
			fmt.Sprintf("statement Sid %q was not found in the bucket policy of %q", sid, bucket),
		)

		return
	}

	statementJSON, err := marshalBucketPolicyStatement(statement)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read bucket policy statement", err.Error())

		return
	}

	bucketID := regional.NewIDString(region, bucket)

	config.ID = types.StringValue(bucketID + "/" + sid)
	config.Bucket = types.StringValue(bucketID)
	config.Region = types.StringValue(region.String())
	config.Statement = types.StringValue(statementJSON)

	config.ProjectID, err = projectIDFromACL(ctx, s3Client, bucket)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read bucket ACL", err.Error())

		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

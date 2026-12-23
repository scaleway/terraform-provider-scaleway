package object

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/structure"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/scaleway-sdk-go/validation"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
)

const (
	// bucketPolicyStatementDefaultVersion is the version used when the statement
	// resource has to initialize a new bucket policy.
	bucketPolicyStatementDefaultVersion = "2023-04-17"
)

//go:embed descriptions/object_bucket_policy_statement_resource.md
var bucketPolicyStatementResourceDescription string

var (
	_ resource.Resource                = (*BucketPolicyStatementResource)(nil)
	_ resource.ResourceWithConfigure   = (*BucketPolicyStatementResource)(nil)
	_ resource.ResourceWithImportState = (*BucketPolicyStatementResource)(nil)
)

// bucketPolicyStatementMutexes serializes read-modify-write operations on the same
// bucket within this provider process. Distinct applies on distinct states cannot be
// serialized this way, but their updates converge when they are applied again.
var bucketPolicyStatementMutexes sync.Map

func lockBucketPolicyStatement(region scw.Region, bucket string) func() {
	key := regional.NewIDString(region, bucket)
	value, _ := bucketPolicyStatementMutexes.LoadOrStore(key, &sync.Mutex{})

	mutex, ok := value.(*sync.Mutex)
	if !ok {
		return func() {}
	}

	mutex.Lock()

	return mutex.Unlock
}

func NewBucketPolicyStatementResource() resource.Resource {
	return &BucketPolicyStatementResource{}
}

type BucketPolicyStatementResource struct {
	meta *meta.Meta
}

type bucketPolicyStatementResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Bucket    types.String `tfsdk:"bucket"`
	Statement types.String `tfsdk:"statement"`
	Region    types.String `tfsdk:"region"`
	ProjectID types.String `tfsdk:"project_id"`
}

// bucketPolicyStatementTarget contains the information needed to locate a statement
// in a bucket policy.
type bucketPolicyStatementTarget struct {
	Region    scw.Region
	Bucket    string
	Sid       string
	ProjectID string
}

func (r *BucketPolicyStatementResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_object_bucket_policy_statement"
}

func (r *BucketPolicyStatementResource) Schema(
	_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: bucketPolicyStatementResourceDescription,
		Description:         bucketPolicyStatementResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The regional ID of the statement, in the `{region}/{bucket}/{sid}` format.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"bucket": schema.StringAttribute{
				Required:    true,
				Description: "The bucket's name or regional ID.",
				PlanModifiers: []planmodifier.String{
					regional.LocalityPlanModifier(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"statement": schema.StringAttribute{
				Required: true,
				Description: "The policy statement document. This is a JSON formatted string. It must contain a non-empty, unique `Sid`." +
					"If an Sid ends with `@<UUID>, this suffix will be trimmed and the UUID will be parsed as a project ID.`" +
					"Set the `project_id` argument explicitly if that UUID is not the bucket's project ID.",
				PlanModifiers: []planmodifier.String{
					bucketPolicyStatementEquivalentPlanModifier{},
				},
			},
			"region": regional.SchemaAttributeComputed("The region you want to attach the resource to"),
			"project_id": account.ProjectIDSchemaFw("The project ID the bucket belongs to. " +
				"This takes precedence over an Sid's `@<UUID>` suffix.",
			),
		},
	}
}

func (r *BucketPolicyStatementResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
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
}

func (r *BucketPolicyStatementResource) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	var plan bucketPolicyStatementResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	state, diags := r.putStatement(ctx, &plan, "")
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BucketPolicyStatementResource) Update(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	var plan bucketPolicyStatementResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	var state bucketPolicyStatementResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	_, oldSid, err := parseStatementAndSid(state.Statement.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve statement ID", err.Error())

		return
	}

	newState, diags := r.putStatement(ctx, &plan, oldSid)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *BucketPolicyStatementResource) Delete(
	ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse,
) {
	var state bucketPolicyStatementResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	target, err := r.resolveStatementTarget(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve bucket policy statement state", err.Error())

		return
	}

	s3Client, err := NewS3ClientFromMetaWithProjectID(ctx, r.meta, target.Region.String(), target.ProjectID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create S3 client", err.Error())

		return
	}

	unlock := lockBucketPolicyStatement(target.Region, target.Bucket)
	defer unlock()

	doc, err := getBucketPolicyDocument(ctx, s3Client, target.Bucket)
	if err != nil {
		if IsS3Err(err, ErrCodeNoSuchBucketPolicy, "") || IsS3Err(err, ErrCodeNoSuchBucket, "") {
			return
		}

		resp.Diagnostics.AddError("Failed to read bucket policy", err.Error())

		return
	}

	if !doc.hasStatement(target.Sid) {
		return
	}

	doc.removeStatement(target.Sid)

	if len(doc.Statements) == 0 {
		_, err = s3Client.DeleteBucketPolicy(ctx, &s3.DeleteBucketPolicyInput{
			Bucket: aws.String(target.Bucket),
		})
		if err != nil && !IsS3Err(err, ErrCodeNoSuchBucketPolicy, "") && !IsS3Err(err, ErrCodeNoSuchBucket, "") {
			resp.Diagnostics.AddError("error deleting SCW Object policy", err.Error())
		}

		return
	}

	if err := putBucketPolicyDocument(ctx, s3Client, target.Bucket, doc); err != nil {
		resp.Diagnostics.AddError("error putting SCW bucket policy", err.Error())
	}
}

func (r *BucketPolicyStatementResource) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	var state bucketPolicyStatementResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	target, err := r.resolveStatementTarget(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve bucket policy statement state", err.Error())

		return
	}

	if state.ProjectID.IsNull() && target.ProjectID != "" {
		state.ProjectID = types.StringValue(target.ProjectID)
	}

	projectID, err := meta.ExtractFrameworkProjectID(state.ProjectID, r.meta.ScwClient())
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve project ID", err.Error())

		return
	}

	s3Client, err := NewS3ClientFromMetaWithProjectID(ctx, r.meta, target.Region.String(), projectID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create S3 client", err.Error())

		return
	}

	tflog.Debug(ctx, fmt.Sprintf("SCW bucket policy statement, read for bucket: %s, sid: %s", target.Bucket, target.Sid))

	doc, err := getBucketPolicyDocument(ctx, s3Client, target.Bucket)
	if err != nil {
		if IsS3Err(err, ErrCodeNoSuchBucketPolicy, "") || IsS3Err(err, ErrCodeNoSuchBucket, "") {
			tflog.Warn(ctx, fmt.Sprintf("[WARN] SCW Bucket Policy Statement (%s) not found, removing from state", state.ID.ValueString()))
			resp.State.RemoveResource(ctx)

			return
		}

		resp.Diagnostics.AddError("Failed to read bucket policy", err.Error())

		return
	}

	statement, found := doc.findStatement(target.Sid)
	if !found {
		tflog.Warn(ctx, fmt.Sprintf("[WARN] SCW Bucket Policy Statement (%s) not found, removing from state", state.ID.ValueString()))
		resp.State.RemoveResource(ctx)

		return
	}

	statementJSON, err := marshalBucketPolicyStatement(statement)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read bucket policy statement", err.Error())

		return
	}

	// Update statement in state if statement was changed on remote side
	if !bucketPolicyStatementsEquivalent(state.Statement.ValueString(), statementJSON) {
		state.Statement = types.StringValue(statementJSON)
	}

	if state.Bucket.IsNull() || state.Bucket.ValueString() == "" {
		state.Bucket = types.StringValue(regional.NewIDString(target.Region, target.Bucket))
	}

	state.Region = types.StringValue(target.Region.String())
	state.ID = types.StringValue(regional.NewIDString(target.Region, target.Bucket) + "/" + target.Sid)

	if state.ProjectID.IsNull() {
		projectID, err := projectIDFromACL(ctx, s3Client, target.Bucket)
		if err != nil {
			resp.Diagnostics.AddWarning("Failed to read bucket ACL", err.Error())
		} else {
			state.ProjectID = projectID
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BucketPolicyStatementResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// putStatement adds a statement to the bucket policy or replaces an existing one.
// oldSid is empty on creation.
func (r *BucketPolicyStatementResource) putStatement(
	ctx context.Context, plan *bucketPolicyStatementResourceModel, oldSid string,
) (bucketPolicyStatementResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	region, err := meta.ExtractFrameworkRegion(plan.Region, r.meta.ScwClient())
	if err != nil {
		diags.AddError("Failed to resolve region", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	regionalID := regional.ExpandID(plan.Bucket.ValueString())
	bucket := regionalID.ID

	if regionalID.Region != "" {
		region = regionalID.Region
	}

	projectID, err := meta.ExtractFrameworkProjectID(plan.ProjectID, r.meta.ScwClient())
	if err != nil {
		diags.AddError("Failed to resolve project ID", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	statement, sid, err := parseStatementAndSid(plan.Statement.ValueString())
	if err != nil {
		diags.AddError("Invalid statement", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	statementJSON, err := marshalBucketPolicyStatement(statement)
	if err != nil {
		diags.AddError("Invalid statement", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	s3Client, err := NewS3ClientFromMetaWithProjectID(ctx, r.meta, region.String(), projectID)
	if err != nil {
		diags.AddError("Failed to create S3 client", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	unlock := lockBucketPolicyStatement(region, bucket)
	defer unlock()

	doc, err := getBucketPolicyDocument(ctx, s3Client, bucket)
	if err != nil {
		if !IsS3Err(err, ErrCodeNoSuchBucketPolicy, "") {
			diags.AddError("Failed to read bucket policy", err.Error())

			return bucketPolicyStatementResourceModel{}, diags
		}

		doc = newBucketPolicyDocument(bucket)
	}

	// If this is an update, remove the old statement before adding the new one
	if oldSid != "" {
		doc.removeStatement(oldSid)
	}

	// Check if a statement already uses the new Sid
	if existing, found := doc.findStatement(sid); found {
		// If this is a Create and the statement is the same, no-op and
		// the existing statement is adopted rather than rewritten.
		// This makes the function idempotent and fixes the state when a previous
		// "Create" crashed after creating the statement.
		// We still issue a warning in case this was not a crash and the statement is
		// already managed by another resource.
		if oldSid == "" && existingStatementMatches(existing, statementJSON) {
			diags.AddWarning(
				"Existing statement adopted instead of written",
				fmt.Sprintf(
					"A statement with Sid %q already exists in the bucket policy of %q with equivalent content. "+
						"The existing statement was adopted instead of writing a new one. "+
						"This is expected when a previous apply was interrupted after writing the policy. "+
						"If another resource also declared a statement with this Sid, both "+
						"resources now manage the same statement.",
					sid,
					bucket,
				),
			)

			return r.statementState(ctx, s3Client, plan, region, bucket, sid, statementJSON)
		}

		// Else, two cases:
		// - Create, and the statement's Sid already exists but is not equivalent
		// - Update, and the updated Sid for the currently handled statement is already taken
		// In both cases, we cannot proceed.

		importID := regional.NewIDString(region, bucket) + "/" + sid

		diags.AddError(
			"Statement already exists",
			fmt.Sprintf(
				"Cannot add statement Sid %q: a different statement with this Sid already exists in the bucket policy of %q. "+
					"Use a different Sid, or import the existing resource with `terraform import <resource_address> %s`.",
				sid,
				bucket,
				importID,
			),
		)

		return bucketPolicyStatementResourceModel{}, diags
	}

	doc.Statements = append(doc.Statements, statement)

	if err := putBucketPolicyDocument(ctx, s3Client, bucket, doc); err != nil {
		diags.AddError("error putting SCW bucket policy", err.Error())

		return bucketPolicyStatementResourceModel{}, diags
	}

	return r.statementState(ctx, s3Client, plan, region, bucket, sid, statementJSON)
}

// existingStatementMatches reports whether an existing statement is semantically
// equivalent to the statement being created.
func existingStatementMatches(existing map[string]any, statementJSON string) bool {
	existingJSON, err := marshalBucketPolicyStatement(existing)
	if err != nil {
		return false
	}

	return bucketPolicyStatementsEquivalent(existingJSON, statementJSON)
}

func (r *BucketPolicyStatementResource) statementState(
	ctx context.Context, s3Client *s3.Client, plan *bucketPolicyStatementResourceModel,
	region scw.Region, bucket, sid, statementJSON string,
) (bucketPolicyStatementResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	state := bucketPolicyStatementResourceModel{
		ID:        types.StringValue(regional.NewIDString(region, bucket) + "/" + sid),
		Bucket:    plan.Bucket,
		Statement: types.StringValue(statementJSON),
		Region:    types.StringValue(region.String()),
		ProjectID: plan.ProjectID,
	}

	if plan.ProjectID.IsNull() || plan.ProjectID.IsUnknown() {
		projectID, err := projectIDFromACL(ctx, s3Client, bucket)
		if err != nil {
			diags.AddWarning("Failed to read bucket ACL", err.Error())

			state.ProjectID = types.StringNull()
		} else {
			state.ProjectID = projectID
		}
	}

	return state, diags
}

// resolveStatementTarget resolves the region, bucket, Sid and project ID that
// identify a statement, from the resource state. It is the single resolution
// path used by Read and Delete and gives precedence to state values before
// ID-parsed values.
func (r *BucketPolicyStatementResource) resolveStatementTarget(
	_ context.Context, state *bucketPolicyStatementResourceModel,
) (bucketPolicyStatementTarget, error) {
	var target bucketPolicyStatementTarget

	// Fall back to ID-parsed values
	if idTarget, err := parseBucketPolicyStatementID(state.ID.ValueString()); err == nil {
		target.Region = idTarget.Region
		target.Bucket = idTarget.Bucket
		target.Sid = idTarget.Sid
		target.ProjectID = idTarget.ProjectID
	}

	// Replace with the "bucket" attribute for region, if prefix is present
	if target.Bucket == "" {
		regionalID := regional.ExpandID(state.Bucket.ValueString())
		target.Bucket = regionalID.ID

		if regionalID.Region != "" {
			target.Region = regionalID.Region
		}
	}

	// If "region" is still empty, set the default value
	if target.Region == "" {
		region, err := meta.ExtractFrameworkRegion(state.Region, r.meta.ScwClient())
		if err != nil {
			return bucketPolicyStatementTarget{}, err
		}

		target.Region = region
	}

	// The statement stored in state is the authoritative source for the Sid.
	if _, sid, err := parseStatementAndSid(state.Statement.ValueString()); err == nil {
		if target.Sid != "" && sid != target.Sid {
			// If the Sid changed (or the "@<UUID>" was removed by the parse
			// function), forget the ID-parsed project ID and read it from
			// the full statement.
			target.ProjectID = sidProjectID(sid)
		}

		target.Sid = sid
	} else if target.Sid == "" {
		return bucketPolicyStatementTarget{}, err
	}

	// Replace project ID with the state value if present. Don't use
	// "ExtractFrameworkProjectID" to avoid overwriting the ID-parsed value.
	// If the resulting project ID is empty, it will be resolved later.
	if projectID := state.ProjectID.ValueString(); projectID != "" {
		target.ProjectID = projectID
	}

	return target, nil
}

// policyDocument is a bucket policy represented as a generic JSON object so that
// unknown fields are preserved when the policy is updated.
type policyDocument struct {
	raw        map[string]any
	Version    string
	ID         string
	Statements []map[string]any
}

func newBucketPolicyDocument(bucket string) *policyDocument {
	return &policyDocument{
		raw:     map[string]any{},
		Version: bucketPolicyStatementDefaultVersion,
		ID:      bucket,
	}
}

func parseBucketPolicyDocument(policy string) (*policyDocument, error) {
	if strings.TrimSpace(policy) == "" {
		return nil, errors.New("bucket policy is empty")
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(policy), &raw); err != nil {
		return nil, fmt.Errorf("failed to parse bucket policy: %w", err)
	}

	doc := &policyDocument{raw: raw}

	if version, ok := raw["Version"].(string); ok {
		doc.Version = version
	}

	if id, ok := raw["Id"].(string); ok {
		doc.ID = id
	}

	switch statements := raw["Statement"].(type) {
	case nil:
	case map[string]any:
		doc.Statements = []map[string]any{statements}
	case []any:
		for _, item := range statements {
			statement, ok := item.(map[string]any)
			if !ok {
				return nil, errors.New("bucket policy contains an invalid statement")
			}

			doc.Statements = append(doc.Statements, statement)
		}
	default:
		return nil, errors.New("bucket policy contains an invalid Statement field")
	}

	return doc, nil
}

func (d *policyDocument) findStatement(sid string) (map[string]any, bool) {
	for _, statement := range d.Statements {
		if statementSid(statement) == sid {
			return statement, true
		}
	}

	return nil, false
}

func (d *policyDocument) hasStatement(sid string) bool {
	_, found := d.findStatement(sid)

	return found
}

func (d *policyDocument) removeStatement(sid string) {
	statements := make([]map[string]any, 0, len(d.Statements))

	for _, statement := range d.Statements {
		if statementSid(statement) == sid {
			continue
		}

		statements = append(statements, statement)
	}

	d.Statements = statements
}

func (d *policyDocument) toJSON() (string, error) {
	if d.Version == "" {
		d.Version = bucketPolicyStatementDefaultVersion
	}

	statements := make([]any, len(d.Statements))
	for i, statement := range d.Statements {
		statements[i] = statement
	}

	d.raw["Version"] = d.Version
	d.raw["Statement"] = statements

	if d.ID != "" {
		d.raw["Id"] = d.ID
	}

	policy, err := json.Marshal(d.raw)
	if err != nil {
		return "", err
	}

	return structure.NormalizeJsonString(string(policy))
}

func getBucketPolicyDocument(ctx context.Context, s3Client *s3.Client, bucket string) (*policyDocument, error) {
	policy, err := s3Client.GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{
		Bucket: aws.String(bucket),
	})
	if err != nil {
		return nil, err
	}

	if policy == nil || policy.Policy == nil {
		return nil, errors.New("bucket policy is empty")
	}

	return parseBucketPolicyDocument(aws.ToString(policy.Policy))
}

func putBucketPolicyDocument(
	ctx context.Context, s3Client *s3.Client, bucket string, doc *policyDocument,
) error {
	policy, err := doc.toJSON()
	if err != nil {
		return err
	}

	tflog.Debug(ctx, fmt.Sprintf("[DEBUG] SCW bucket: %s, put policy: %s", bucket, policy))

	params := &s3.PutBucketPolicyInput{
		Bucket: aws.String(bucket),
		Policy: aws.String(policy),
	}

	err = retry.RetryContext(ctx, 1*time.Minute, func() *retry.RetryError {
		_, err := s3Client.PutBucketPolicy(ctx, params)
		if IsS3Err(err, "MalformedPolicy", "") {
			return retry.RetryableError(err)
		}

		if err != nil {
			return retry.NonRetryableError(err)
		}

		return nil
	})
	if TimedOut(err) {
		_, err = s3Client.PutBucketPolicy(ctx, params)
	}

	return err
}

func parseStatementAndSid(statementJSON string) (map[string]any, string, error) {
	if strings.TrimSpace(statementJSON) == "" {
		return nil, "", errors.New("statement is empty")
	}

	var statement map[string]any
	if err := json.Unmarshal([]byte(statementJSON), &statement); err != nil {
		return nil, "", fmt.Errorf("statement is not valid JSON: %w", err)
	}

	sid := statementSid(statement)
	if sid == "" {
		return nil, "", errors.New("statement must contain a non-empty Sid")
	}

	return statement, sid, nil
}

func statementSid(statement map[string]any) string {
	sid, _ := statement["Sid"].(string)

	return sid
}

func marshalBucketPolicyStatement(statement map[string]any) (string, error) {
	raw, err := json.Marshal(statement)
	if err != nil {
		return "", err
	}

	return structure.NormalizeJsonString(string(raw))
}

// Returns a boolean, `true` if both statements are semantically equivalent.
//
// The API normalizes some fields: it may return a string instead of a
// single-element array, and it does not preserve the order of lists, including
// the lists nested in Condition blocks.
func bucketPolicyStatementsEquivalent(oldStatement, newStatement string) bool {
	var oldJSON, newJSON any

	if err := json.Unmarshal([]byte(oldStatement), &oldJSON); err != nil {
		return false
	}

	if err := json.Unmarshal([]byte(newStatement), &newJSON); err != nil {
		return false
	}

	return reflect.DeepEqual(
		normalizeBucketPolicyStatement(oldJSON),
		normalizeBucketPolicyStatement(newJSON),
	)
}

func normalizeBucketPolicyStatement(value any) any {
	statement, ok := value.(map[string]any)
	if !ok {
		return value
	}

	normalized := make(map[string]any, len(statement))

	for key, field := range statement {
		normalized[key] = normalizePolicyValue(field)
	}

	return normalized
}

// normalizePolicyValue recursively normalizes a field of a policy statement so
// that two statements the API would consider identical compare equal (order and
// single-element lists can be string).
func normalizePolicyValue(value any) any {
	switch typed := value.(type) {
	case string:
		return []string{typed}
	case []any:
		if items, ok := stringListItems(typed); ok {
			slices.Sort(items)

			return items
		}

		normalized := make([]any, len(typed))
		for i, item := range typed {
			normalized[i] = normalizePolicyValue(item)
		}

		return normalized
	case map[string]any:
		normalized := make(map[string]any, len(typed))
		for key, field := range typed {
			normalized[key] = normalizePolicyValue(field)
		}

		return normalized
	default:
		return value
	}
}

// stringListItems converts a JSON array into a string slice when every element
// is a string. It reports false for any other array, which is left unnormalized.
func stringListItems(items []any) ([]string, bool) {
	result := make([]string, len(items))

	for i, item := range items {
		item, ok := item.(string)
		if !ok {
			return nil, false
		}

		result[i] = item
	}

	return result, true
}

// sidProjectID returns the project ID carried by a trailing "@<UUID>" suffix of
// a statement Sid. Returns an empty string if no such suffix is present.
func sidProjectID(sid string) string {
	if index := strings.LastIndex(sid, "@"); index >= 0 &&
		len(sid) > index &&
		validation.IsUUID(sid[index+1:]) {
		return sid[index+1:]
	}

	return ""
}

// parseBucketPolicyStatementID parses a `{region}/{bucket}/{sid}` identifier.
// The optional project ID is appended after an `@`, as for other Object Storage resources.
// A project ID is a UUID; any other `@` suffix is considered part of the Sid.
// If another reference to the Sid value is available, use it instead.
func parseBucketPolicyStatementID(id string) (bucketPolicyStatementTarget, error) {
	if strings.TrimSpace(id) == "" {
		return bucketPolicyStatementTarget{}, errors.New("id is empty")
	}

	projectID := sidProjectID(id)
	if projectID != "" {
		// Here, we systematically remove the @UUID suffix even in case it is part of
		// the Sid. The correct Sid is resolved again from the statement content later,
		// see "resolveStatementTarget".
		id = strings.TrimSuffix(id, "@"+projectID)
	}

	parts := strings.SplitN(id, "/", 3)
	if len(parts) != 3 {
		return bucketPolicyStatementTarget{}, fmt.Errorf("invalid bucket policy statement ID '%q', expected {region}/{bucket}/{sid}", id)
	}

	region, err := scw.ParseRegion(parts[0])
	if err != nil {
		return bucketPolicyStatementTarget{}, fmt.Errorf("could not parse region in bucket policy statement ID '%q': %w", id, err)
	}

	if parts[1] == "" || parts[2] == "" {
		return bucketPolicyStatementTarget{}, fmt.Errorf("invalid bucket policy statement ID '%q', expected {region}/{bucket}/{sid}", id)
	}

	return bucketPolicyStatementTarget{
		Region:    region,
		Bucket:    parts[1],
		Sid:       parts[2],
		ProjectID: projectID,
	}, nil
}

// bucketPolicyStatementEquivalentPlanModifier suppresses plan diffs when the
// configured statement JSON is semantically equivalent to the prior state.
type bucketPolicyStatementEquivalentPlanModifier struct{}

func (bucketPolicyStatementEquivalentPlanModifier) Description(_ context.Context) string {
	return "Suppresses diffs for semantically equivalent bucket policy statement JSON."
}

func (bucketPolicyStatementEquivalentPlanModifier) MarkdownDescription(_ context.Context) string {
	return "Suppresses diffs for semantically equivalent bucket policy statement JSON."
}

func (bucketPolicyStatementEquivalentPlanModifier) PlanModifyString(
	_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.PlanValue.IsNull() || req.PlanValue.IsUnknown() || req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}

	if bucketPolicyStatementsEquivalent(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

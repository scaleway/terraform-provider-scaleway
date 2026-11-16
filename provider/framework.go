package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/functions"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/annotations"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/applesilicon"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/autoscaling"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/baremetal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/billing"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/block"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/cockpit"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/datalab"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/dataorchestrator"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/domain"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/file"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/iam"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/ipam"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/jobs"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/kafka"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/keymanager"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/lb"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/mailbox"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/messageq"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/mongodb"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/opensearch"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/partner"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/rdb"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/redis"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/s2svpn"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/scwconfig"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/secret"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/tem"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/vpc"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/vpcgw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/webhosting"
)

var (
	_ provider.Provider                   = (*ScalewayProvider)(nil)
	_ provider.ProviderWithActions        = (*ScalewayProvider)(nil)
	_ provider.ProviderWithListResources  = (*ScalewayProvider)(nil)
	_ provider.ProviderWithValidateConfig = (*ScalewayProvider)(nil)
)

type ScalewayProvider struct {
	providerMeta *meta.Meta
}

type EndpointModel struct {
	S3 types.String `tfsdk:"s3"`
}

func NewFrameworkProvider(m *meta.Meta) func() provider.Provider {
	return func() provider.Provider {
		return &ScalewayProvider{providerMeta: m}
	}
}

func (p *ScalewayProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "scaleway"
}

type ScalewayProviderModel struct {
	Endpoints          types.Set    `tfsdk:"endpoints"`
	DefaultAnnotations types.Map    `tfsdk:"default_annotations"`
	AccessKey          types.String `tfsdk:"access_key"`
	SecretKey          types.String `tfsdk:"secret_key"`
	Profile            types.String `tfsdk:"profile"`
	ProjectID          types.String `tfsdk:"project_id"`
	OrganizationID     types.String `tfsdk:"organization_id"`
	APIURL             types.String `tfsdk:"api_url"`
	Region             types.String `tfsdk:"region"`
	Zone               types.String `tfsdk:"zone"`
	S3UsePathStyle     types.Bool   `tfsdk:"s3_use_path_style"`
}

func (p *ScalewayProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"access_key": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway access key.",
			},
			"secret_key": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway secret Key.",
			},
			"profile": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway profile to use.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway project ID.",
			},
			"organization_id": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway organization ID.",
			},
			"api_url": schema.StringAttribute{
				Optional:    true,
				Description: "The Scaleway API URL to use.",
			},
			"region": schema.StringAttribute{
				Optional:    true,
				Description: "The region you want to attach the resource to",
			},
			"zone": schema.StringAttribute{
				Optional:    true,
				Description: "The zone you want to attach the resource to",
			},
			"s3_use_path_style": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to enable the request to use path-style addressing.",
			},
			"default_annotations": schema.MapAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "Default annotations to apply across all resources as key→value name pairs. " +
					"Keys and values are created (or found by name) during provider configuration, " +
					"and a binding is created for each annotated resource. " +
					"To clean up the keys and values left by a previous configuration, " +
					"first apply with default_annotations set to an empty map, then remove it from the configuration.",
			},
		},
		Blocks: map[string]schema.Block{
			"endpoints": schema.SetNestedBlock{
				Description: "Configuration block for customizing service endpoints.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"s3": schema.StringAttribute{
							Optional:    true,
							Description: "Use this to override the default service endpoint URL.",
							Validators: []validator.String{
								stringvalidator.RegexMatches(
									regexp.MustCompile(`^https?://`),
									"must start with 'https://' or 'http://'",
								),
							},
						},
					},
				},
			},
		},
	}
}

// ValidateConfig validates the default annotation key and value names
// against the Annotations API naming rules, so that invalid names are
// reported at plan time with an attribute path instead of failing at
// Configure time.
func (p *ScalewayProvider) ValidateConfig(ctx context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	var data ScalewayProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if data.DefaultAnnotations.IsNull() || data.DefaultAnnotations.IsUnknown() {
		return
	}

	elements := make(map[string]types.String)
	resp.Diagnostics.Append(data.DefaultAnnotations.ElementsAs(ctx, &elements, false)...)

	if resp.Diagnostics.HasError() {
		return
	}

	for key, value := range elements {
		attrPath := path.Root("default_annotations").AtMapKey(key)

		if err := annotations.ValidateAnnotationKeyName(key); err != nil {
			resp.Diagnostics.Append(diag.NewAttributeErrorDiagnostic(
				attrPath,
				"Invalid default annotation key",
				err.Error(),
			))
		}

		if value.IsUnknown() {
			continue
		}

		if err := annotations.ValidateAnnotationValueName(value.ValueString()); err != nil {
			resp.Diagnostics.Append(diag.NewAttributeErrorDiagnostic(
				attrPath,
				"Invalid default annotation value",
				err.Error(),
			))
		}
	}
}

func modelToFrameworkConfig(ctx context.Context, model *ScalewayProviderModel) *meta.FrameworkProviderConfig {
	config := &meta.FrameworkProviderConfig{}

	if !model.AccessKey.IsNull() && !model.AccessKey.IsUnknown() {
		config.AccessKey = model.AccessKey.ValueString()
	}

	if !model.SecretKey.IsNull() && !model.SecretKey.IsUnknown() {
		config.SecretKey = model.SecretKey.ValueString()
	}

	if !model.Profile.IsNull() && !model.Profile.IsUnknown() {
		config.ProfileName = model.Profile.ValueString()
	}

	if !model.ProjectID.IsNull() && !model.ProjectID.IsUnknown() {
		config.ProjectID = model.ProjectID.ValueString()
	}

	if !model.OrganizationID.IsNull() && !model.OrganizationID.IsUnknown() {
		config.OrganizationID = model.OrganizationID.ValueString()
	}

	if !model.Region.IsNull() && !model.Region.IsUnknown() {
		config.Region = model.Region.ValueString()
	}

	if !model.Zone.IsNull() && !model.Zone.IsUnknown() {
		config.Zone = model.Zone.ValueString()
	}

	if !model.APIURL.IsNull() && !model.APIURL.IsUnknown() {
		config.APIURL = model.APIURL.ValueString()
	}

	if !model.Endpoints.IsNull() && !model.Endpoints.IsUnknown() {
		config.Endpoints = make(map[string]string)

		var endpoints []EndpointModel

		diags := model.Endpoints.ElementsAs(ctx, &endpoints, false)
		if !diags.HasError() {
			for _, endpoint := range endpoints {
				if !endpoint.S3.IsNull() && !endpoint.S3.IsUnknown() {
					config.Endpoints["s3"] = endpoint.S3.ValueString()
				}
			}
		}
	}

	if !model.S3UsePathStyle.IsNull() && !model.S3UsePathStyle.IsUnknown() {
		s3UsePathStyle := model.S3UsePathStyle.ValueBool()
		config.S3UsePathStyle = &s3UsePathStyle
	}

	if !model.DefaultAnnotations.IsNull() && !model.DefaultAnnotations.IsUnknown() {
		annotationsMap := make(map[string]string)
		elements := model.DefaultAnnotations.Elements()

		for key, value := range elements {
			if strVal, ok := value.(types.String); ok {
				annotationsMap[key] = strVal.ValueString()
			}
		}

		config.DefaultAnnotations = annotationsMap
	}

	return config
}

func (p *ScalewayProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data *ScalewayProviderModel

	// Read configuration data into model
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var m *meta.Meta

	if p.providerMeta != nil {
		// Use pre-injected meta (from tests or config)
		resp.Diagnostics.Append(diag.NewWarningDiagnostic("using provider meta already initialized", "meta provider not empty"))

		m = p.providerMeta
	} else {
		frameworkConfig := &meta.FrameworkProviderConfig{}
		if data != nil {
			frameworkConfig = modelToFrameworkConfig(ctx, data)
		}

		var err error

		m, err = meta.NewMetaFromFrameworkConfig(ctx, frameworkConfig, req.TerraformVersion)
		if err != nil {
			resp.Diagnostics.AddError("error creating meta", err.Error())

			return
		}

		ok, message, err := m.HasMultipleVariableSources()
		if err != nil {
			resp.Diagnostics.Append(diag.NewWarningDiagnostic(
				"Error checking multiple variable sources",
				err.Error(),
			))

			return
		}

		if ok {
			resp.Diagnostics.Append(diag.NewWarningDiagnostic(
				"Multiple variable sources detected, please make sure the right credentials are used",
				message,
			))
		}
	}

	if err := annotations.ResolveDefaultsOnMeta(ctx, m); err != nil {
		resp.Diagnostics.AddError("error resolving default annotations", err.Error())

		return
	}

	resp.ResourceData = m
	resp.DataSourceData = m
	resp.ActionData = m
	resp.EphemeralResourceData = m
	resp.ListResourceData = m
}

func (p *ScalewayProvider) Resources(_ context.Context) []func() resource.Resource {
	// Wrap all Framework resources so that default annotation bindings
	// are reconciled on Create and Update (and default bindings are deleted
	// on Delete) for any resource that exposes a Computed "srn" attribute.
	// This is a no-op when no default annotations are configured or when the
	// resource has no Computed "srn" field.
	wrapped := []func() resource.Resource{
		annotations.NewAnnotationsBindingResource,
		annotations.NewAnnotationsKeyResource,
		annotations.NewAnnotationsValueResource,
		autoscaling.NewAutoScalingGroupResource,
		billing.NewBudgetAlertNotificationResource,
		billing.NewBudgetAlertResource,
		billing.NewBudgetResource,
		block.NewSnapshotResource,
		block.NewVolumeResource,
		datalab.NewDatalabResource,
		dataorchestrator.NewWorkflowResource,
		file.NewFileSystemResource,
		iam.NewSamlCertificateResource,
		iam.NewSamlResource,
		iam.NewScimResource,
		iam.NewScimTokenResource,
		instance.NewTemplateResource,
		jobs.NewTriggerResource,
		keymanager.NewKeyMaterialResource,
		mailbox.NewAliasResource,
		mailbox.NewDomainResource,
		mailbox.NewForwardingResource,
		mailbox.NewMailboxResource,
		messageq.NewDeploymentResource,
		messageq.NewUserResource,
		vpc.NewObjectStoragePrivateAccessResource,
		object.NewBucketPolicyResource,
		partner.NewPartnerOrganizationResource,
		webhosting.NewWebhostingResource,
	}

	resources := make([]func() resource.Resource, len(wrapped))

	for i, r := range wrapped {
		resources[i] = annotations.WithDefaultBindingsFramework(r)
	}

	return resources
}

func (p *ScalewayProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{
		cockpit.NewTokenEphemeralResource,
		iam.NewApiKeyEphemeralResource,
		keymanager.NewDecryptEphemeralResource,
		keymanager.NewEncryptEphemeralResource,
		keymanager.NewGenerateDataKeyEphemeralResource,
		keymanager.NewSignEphemeralResource,
		scwconfig.NewScwConfigEphemeralResource,
		secret.NewVersionEphemeralResource,
	}
}

func (p *ScalewayProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		annotations.NewAnnotationsKeyDataSource,
		annotations.NewAnnotationsValueDataSource,
		annotations.NewAnnotationsBindingDataSource,
		billing.NewBudgetDataSource,
		billing.NewBudgetAlertDataSource,
		billing.NewBudgetAlertNotificationDataSource,
		block.NewSnapshotDataSource,
		block.NewSnapshotsDataSource,
		block.NewVolumeDataSource,
		cockpit.NewGrafanaProductDashboardDataSource,
		cockpit.NewGrafanaProductDashboardsDataSource,
		datalab.NewDatalabDataSource,
		datalab.NewDatalabsDataSource,
		dataorchestrator.NewWorkflowDataSource,
		dataorchestrator.NewWorkflowRunDataSource,
		iam.NewSamlDataSource,
		iam.NewSamlCertificateDataSource,
		iam.NewScimDataSource,
		iam.NewScimTokenDataSource,
		kafka.NewVersionDataSource,
		mailbox.NewMailboxDataSource,
		messageq.NewCertificateAuthorityDataSource,
		messageq.NewDeploymentDataSource,
		messageq.NewNodeTypeDataSource,
		messageq.NewVersionDataSource,
		object.NewBucketPolicyDataSource,
		rdb.NewInstanceLogDataSource,
		rdb.NewInstanceLogsDataSource,
		rdb.NewInstanceLogsDetailsDataSource,
		webhosting.NewOfferDataSource,
		webhosting.NewWebhostingDataSource,
	}
}

func (p *ScalewayProvider) Actions(_ context.Context) []func() action.Action {
	return []func() action.Action{
		applesilicon.NewRebootServerAction,
		baremetal.NewBaremetalServerAction,
		block.NewExportSnapshot,
		cockpit.NewGrafanaSyncDataSourcesAction,
		cockpit.NewTriggerTestAlertAction,
		dataorchestrator.NewPauseWorkflowRunAction,
		dataorchestrator.NewResumeWorkflowRunAction,
		dataorchestrator.NewStartWorkflowAction,
		dataorchestrator.NewTerminateWorkflowRunAction,
		iam.NewSamlConfigurationAction,
		instance.NewCreateSnapshot,
		instance.NewExportSnapshot,
		instance.NewServerAction,
		jobs.NewStartJobDefinitionAction,
		keymanager.NewRotateKeyAction,
		mongodb.NewInstanceSnapshotAction,
		partner.NewPartnerOrganizationLockAction,
		partner.NewPartnerOrganizationUnlockAction,
		partner.NewPartnerOrganizationRequestAdminRoleAction,
		rdb.NewDatabaseBackupExportAction,
		rdb.NewDatabaseBackupRestoreAction,
		rdb.NewInstanceCertificateRenewAction,
		rdb.NewInstanceApplyMaintenanceAction,
		rdb.NewInstanceRestartAction,
		rdb.NewInstanceLogPrepareAction,
		rdb.NewInstanceLogsPurgeAction,
		rdb.NewInstanceSnapshotAction,
		rdb.NewReadReplicaPromoteAction,
		rdb.NewReadReplicaResetAction,
		s2svpn.NewConnectionEnableRoutePropagationAction,
		s2svpn.NewConnectionDisableRoutePropagationAction,
		tem.NewOfferSubscriptionUpdateAction,
		vpcgw.NewRefreshSSHKeysAction,
	}
}

func (p *ScalewayProvider) ListResources(_ context.Context) []func() list.ListResource {
	return []func() list.ListResource{
		account.NewProjectListResource,
		block.NewSnapshotListResource,
		block.NewVolumeListResource,
		domain.NewRecordListResource,
		domain.NewZoneListResource,
		file.NewFileSystemListResource,
		iam.NewAPIKeyListResource,
		iam.NewApplicationListResource,
		iam.NewGroupListResource,
		iam.NewPolicyListResource,
		iam.NewSSHKeyListResource,
		iam.NewUserListResource,
		ipam.NewIPListResource,
		keymanager.NewKeyListResource,
		lb.NewBackendListResource,
		lb.NewFrontendListResource,
		lb.NewLbListResource,
		mongodb.NewInstanceListResource,
		object.NewBucketListResource,
		opensearch.NewDeploymentListResource,
		partner.NewPartnerOrganizationListResource,
		rdb.NewDatabaseBackupListResource,
		rdb.NewDatabaseListResource,
		rdb.NewInstanceListResource,
		rdb.NewSnapshotListResource,
		redis.NewClusterListResource,
		secret.NewSecretListResource,
		secret.NewVersionListResource,
		vpc.NewConnectorListResource,
		vpc.NewPrivateNetworkListResource,
		vpc.NewRouteListResource,
		vpc.NewVPCListResource,
		vpcgw.NewIPListResource,
		vpcgw.NewPublicGatewayListResource,
	}
}

func (p *ScalewayProvider) Functions(_ context.Context) []func() function.Function {
	return []func() function.Function{
		functions.NewRegionFromID,
		functions.NewIDFromRegionalID,
	}
}

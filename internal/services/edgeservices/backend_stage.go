package edgeservices

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	edgeservices "github.com/scaleway/scaleway-sdk-go/api/edge_services/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/edge_services_backend_stage_resource.md
var backendStageResourceDescription string

func ResourceBackendStage() *schema.Resource {
	return &schema.Resource{
		Description:   backendStageResourceDescription,
		CreateContext: ResourceBackendStageCreate,
		ReadContext:   ResourceBackendStageRead,
		UpdateContext: ResourceBackendStageUpdate,
		DeleteContext: ResourceBackendStageDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		SchemaVersion: 0,
		SchemaFunc:    backendStageSchema,
		CustomizeDiff: backendStageCustomizeDiff,
		Identity:      identity.DefaultGlobal(),
	}
}

func backendStageSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"pipeline_id": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The ID of the pipeline",
		},
		"s3_backend_config": {
			Type:          schema.TypeList,
			Optional:      true,
			ConflictsWith: []string{"lb_backend_config", "container_backend_config", "function_backend_config"},
			MaxItems:      1,
			Description:   "The Scaleway Object Storage origin bucket (S3) linked to the backend stage",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"bucket_name": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "The name of the Bucket",
					},
					"bucket_region": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "The region of the Bucket",
					},
					"is_website": {
						Type:        schema.TypeBool,
						Optional:    true,
						Description: "Defines whether the bucket website feature is enabled.",
					},
				},
			},
		},
		"lb_backend_config": {
			Type:          schema.TypeList,
			Optional:      true,
			ConflictsWith: []string{"s3_backend_config", "container_backend_config", "function_backend_config"},
			Description:   "The Scaleway Load Balancer origin linked to the backend stage",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"lb_config": {
						Type:        schema.TypeList,
						Optional:    true,
						MaxItems:    1,
						Description: "The Load Balancer configuration",
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"id": {
									Type:             schema.TypeString,
									Optional:         true,
									Description:      "ID of the Load Balancer",
									DiffSuppressFunc: dsf.Locality,
								},
								"frontend_id": {
									Type:             schema.TypeString,
									Optional:         true,
									Description:      "ID of the frontend linked to the Load Balancer",
									DiffSuppressFunc: dsf.Locality,
								},
								"is_ssl": {
									Type:        schema.TypeBool,
									Optional:    true,
									Description: "Defines whether the Load Balancer's frontend handles SSL connections",
								},
								"domain_name": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "Fully Qualified Domain Name (in the format subdomain.example.com) to use in HTTP requests sent towards your Load Balancer",
								},
								"has_websocket": {
									Type:        schema.TypeBool,
									Optional:    true,
									Description: "Defines whether to forward websocket requests to the load balancer",
								},
								"zone": zonal.Schema(),
							},
						},
					},
					"health_check_mode": {
						Type:             schema.TypeString,
						Optional:         true,
						Computed:         true,
						Description:      "Health check mode used to probe the Load Balancer to determine whether it is reachable (`tcp` or `http`)",
						ValidateDiagFunc: verify.ValidateEnum[edgeservices.ScalewayLBBackendConfigHealthCheckMode](),
					},
				},
			},
		},
		"container_backend_config": {
			Type:          schema.TypeList,
			Optional:      true,
			MaxItems:      1,
			ConflictsWith: []string{"s3_backend_config", "lb_backend_config", "function_backend_config"},
			Description:   "The Scaleway Serverless Container backend linked to the backend stage",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"container_id": {
						Type:             schema.TypeString,
						Required:         true,
						Description:      "ID of the Serverless Container",
						DiffSuppressFunc: dsf.Locality,
					},
					"region": regional.Schema(),
				},
			},
		},
		"function_backend_config": {
			Type:          schema.TypeList,
			Optional:      true,
			MaxItems:      1,
			ConflictsWith: []string{"s3_backend_config", "lb_backend_config", "container_backend_config"},
			Description:   "The Scaleway Serverless Function backend linked to the backend stage",
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"function_id": {
						Type:             schema.TypeString,
						Required:         true,
						Description:      "ID of the Serverless Function",
						DiffSuppressFunc: dsf.Locality,
					},
					"region": regional.Schema(),
				},
			},
		},
		"created_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the creation of the backend stage",
		},
		"updated_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date and time of the last update of the backend stage",
		},
		"project_id": account.ProjectIDSchema(),
	}
}

func ResourceBackendStageCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, region, err := edgeServicesAPIWithZoneAndRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	req := &edgeservices.CreateBackendStageRequest{
		PipelineID: d.Get("pipeline_id").(string),
	}

	if s3Config, ok := d.GetOk("s3_backend_config"); ok {
		req.ScalewayS3 = expandS3BackendConfig(s3Config)
	}

	if lbConfig, ok := d.GetOk("lb_backend_config"); ok {
		req.ScalewayLB = expandLBBackendConfig(d, zone, lbConfig)
	}

	if containerConfig, ok := d.GetOk("container_backend_config"); ok {
		req.ScalewayServerlessContainer = expandContainerBackendConfig(containerConfig, region)
	}

	if functionConfig, ok := d.GetOk("function_backend_config"); ok {
		req.ScalewayServerlessFunction = expandFunctionBackendConfig(functionConfig, region)
	}

	backendStage, err := api.CreateBackendStage(req, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	if err = identity.SetGlobalIdentity(d, backendStage.ID); err != nil {
		return diag.FromErr(err)
	}

	return ResourceBackendStageRead(ctx, d, m)
}

func ResourceBackendStageRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, _, err := edgeServicesAPIWithZoneAndRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	backendStage, err := api.GetBackendStage(&edgeservices.GetBackendStageRequest{
		BackendStageID: d.Id(),
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	diags := setBackendStageState(d, backendStage, zone)

	err = identity.SetGlobalIdentity(d, backendStage.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return diags
}

func setBackendStageState(d *schema.ResourceData, backendStage *edgeservices.BackendStage, zone scw.Zone) diag.Diagnostics {
	_ = d.Set("pipeline_id", backendStage.PipelineID)
	_ = d.Set("created_at", types.FlattenTime(backendStage.CreatedAt))
	_ = d.Set("updated_at", types.FlattenTime(backendStage.UpdatedAt))

	if backendStage.ScalewayS3 != nil {
		_ = d.Set("s3_backend_config", flattenS3BackendConfig(backendStage.ScalewayS3))
	}

	if backendStage.ScalewayLB != nil {
		_ = d.Set("lb_backend_config", flattenLBBackendConfig(zone, backendStage.ScalewayLB))
	}

	if backendStage.ScalewayServerlessContainer != nil {
		_ = d.Set("container_backend_config", flattenContainerBackendConfig(backendStage.ScalewayServerlessContainer))
	}

	if backendStage.ScalewayServerlessFunction != nil {
		_ = d.Set("function_backend_config", flattenFunctionBackendConfig(backendStage.ScalewayServerlessFunction))
	}

	return nil
}

func ResourceBackendStageUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api, zone, region, err := edgeServicesAPIWithZoneAndRegion(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	hasChanged := false

	updateRequest := &edgeservices.UpdateBackendStageRequest{
		BackendStageID: d.Id(),
	}

	if d.HasChange("s3_backend_config") {
		updateRequest.ScalewayS3 = expandS3BackendConfig(d.Get("s3_backend_config"))
		hasChanged = true
	}

	if d.HasChange("lb_backend_config") {
		updateRequest.ScalewayLB = expandLBBackendConfig(d, zone, d.Get("lb_backend_config"))
		hasChanged = true
	}

	if d.HasChange("container_backend_config") {
		updateRequest.ScalewayServerlessContainer = expandContainerBackendConfig(d.Get("container_backend_config"), region)
		hasChanged = true
	}

	if d.HasChange("function_backend_config") {
		updateRequest.ScalewayServerlessFunction = expandFunctionBackendConfig(d.Get("function_backend_config"), region)
		hasChanged = true
	}

	if hasChanged {
		_, err := api.UpdateBackendStage(updateRequest, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceBackendStageRead(ctx, d, m)
}

func ResourceBackendStageDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	api := NewEdgeServicesAPI(m)

	err := api.DeleteBackendStage(&edgeservices.DeleteBackendStageRequest{
		BackendStageID: d.Id(),
	}, scw.WithContext(ctx))
	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}

package instance

import (
	"context"
	_ "embed"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	instanceV1 "github.com/scaleway/scaleway-sdk-go/api/instance/v1"
	instance "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/instance_placement_group_resource.md
var placementGroupResourceDescription string

func ResourcePlacementGroup() *schema.Resource {
	return &schema.Resource{
		Description:   placementGroupResourceDescription,
		CreateContext: ResourceInstancePlacementGroupCreate,
		ReadContext:   ResourceInstancePlacementGroupRead,
		UpdateContext: ResourceInstancePlacementGroupUpdate,
		DeleteContext: ResourceInstancePlacementGroupDelete,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Default: schema.DefaultTimeout(defaultInstancePlacementGroupTimeout),
		},
		SchemaVersion: 0,
		SchemaFunc:    placementGroupSchema,
		Identity:      identity.DefaultZonal(),
		CustomizeDiff: func(_ context.Context, diff *schema.ResourceDiff, _ any) error {
			rawActualType, rawPlannedType := diff.GetChange("policy_type")
			rawActualMode, rawPlannedMode := diff.GetChange("policy_mode")

			actualMode, plannedMode := instanceV1.PlacementGroupPolicyMode(rawActualMode.(string)), instanceV1.PlacementGroupPolicyMode(rawPlannedMode.(string))
			actualType, plannedType := instance.PlacementGroupPolicyType(rawActualType.(string)), instance.PlacementGroupPolicyType(rawPlannedType.(string))

			if effectiveType(actualType, actualMode) == effectiveType(plannedType, plannedMode) {
				// panic(fmt.Sprint("equivalent", actualType, actualMode, plannedType, plannedMode))
				_ = diff.Clear("policy_type")
				_ = diff.Clear("policy_mode")
				return nil
			}
			// panic(fmt.Sprint("diff", actualType, actualMode, plannedType, plannedMode))

			return nil
		},
	}
}

func effectiveType(typ_ instance.PlacementGroupPolicyType, mode instanceV1.PlacementGroupPolicyMode) instance.PlacementGroupPolicyType {
	if mode == instanceV1.PlacementGroupPolicyModeEnforced {
		if typ_ == instance.PlacementGroupPolicyTypeMaxAvailability || typ_ == instance.PlacementGroupPolicyTypeMaxAvailabilityEnforced {
			return instance.PlacementGroupPolicyTypeMaxAvailabilityEnforced
		}
		panic("low_latency_enforced isn't supported")
	}

	return typ_
}

func placementGroupSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "The name of the placement group",
		},
		"policy_type": {
			Type:             schema.TypeString,
			Optional:         true,
			Computed:         true,
			Description:      "The operating mode is selected by a policy_type",
			ValidateDiagFunc: verify.ValidateEnum[instance.PlacementGroupPolicyType](),
		},
		"policy_mode": {
			Type:             schema.TypeString,
			Optional:         true,
			Default:          instanceV1.PlacementGroupPolicyModeOptional,
			Description:      "One of the two policy_mode may be selected: enforced or optional.",
			ValidateDiagFunc: verify.ValidateEnum[instanceV1.PlacementGroupPolicyMode](),
			Deprecated:       "Policy mode is deprecated and will be removed with v1 of the Instance API.",
		},
		"policy_respected": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "Is true when the policy is respected.",
			Deprecated:  "policy_respected is deprecated and will be removed with v1 of the Instance API.",
		},
		"tags": {
			Type: schema.TypeList,
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			Optional:    true,
			Description: "The tags associated with the placement group",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the placement group",
		},
		"zone":       zonal.Schema(),
		"project_id": account.ProjectIDSchema(),
	}
}

func ResourceInstancePlacementGroupCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, err := newAPIV2WithZone(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	pg, err := instanceAPI.CreatePlacementGroup(&instance.CreatePlacementGroupRequest{
		Zone:       zone,
		Name:       types.ExpandOrGenerateString(d.Get("name"), "pg"),
		ProjectID:  d.Get("project_id").(string),
		PolicyType: instance.PlacementGroupPolicyType(d.Get("policy_type").(string)),
		Tags:       types.ExpandStrings(d.Get("tags")),
	}, scw.WithContext(ctx))
	if err != nil {
		return diag.FromErr(err)
	}

	// if policyMode, ok := d.GetOk("policy_mode"); ok {
	// 	instanceAPIV1, _, err := newAPIWithZone(d, m)
	// 	if err != nil {
	// 		return diag.FromErr(err)
	// 	}

	// 	_, err = instanceAPIV1.UpdatePlacementGroup(&instanceV1.UpdatePlacementGroupRequest{
	// 		Zone:             zone,
	// 		PlacementGroupID: pg.ID,
	// 		PolicyMode:       new(instanceV1.PlacementGroupPolicyMode(policyMode.(string))),
	// 	}, scw.WithContext(ctx))
	// 	if err != nil {
	// 		return diag.FromErr(err)
	// 	}
	// }

	err = identity.SetZonalIdentity(d, pg.Zone, pg.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	pgV1, err := fetchPlacementGroupV1(ctx, d, m, pg.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return setPlacementGroupState(d, pg, pgV1)
}

func setPlacementGroupState(d *schema.ResourceData, pg *instance.PlacementGroup, pgV1 *instanceV1.PlacementGroup) diag.Diagnostics {
	_ = d.Set("name", pg.Name)
	_ = d.Set("zone", pg.Zone)
	_ = d.Set("project_id", pg.ProjectID)
	_ = d.Set("policy_mode", pgV1.PolicyMode.String())
	_ = d.Set("policy_type", pg.PolicyType.String())
	_ = d.Set("policy_respected", pgV1.PolicyRespected)
	_ = d.Set("tags", pg.Tags)
	_ = d.Set("srn", pg.Srn)

	return nil
}

func ResourceInstancePlacementGroupRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIV2WithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	pg, err := instanceAPI.GetPlacementGroup(&instance.GetPlacementGroupRequest{
		Zone:             zone,
		PlacementGroupID: ID,
	}, scw.WithContext(ctx))
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	err = identity.SetZonalIdentity(d, pg.Zone, pg.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	pgV1, err := fetchPlacementGroupV1(ctx, d, m, pg.ID)
	if err != nil {
		return diag.FromErr(err)
	}

	return setPlacementGroupState(d, pg, pgV1)
}

func ResourceInstancePlacementGroupUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIV2WithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	req := &instance.UpdatePlacementGroupRequest{
		Zone:             zone,
		PlacementGroupID: ID,
	}

	hasChanged := false

	if d.HasChange("name") {
		req.Name = types.ExpandStringPtr(d.Get("name").(string))
		hasChanged = true
	}

	// if d.HasChange("policy_mode") {
	// 	instanceAPIV1, _, _, err := NewAPIWithZoneAndID(m, d.Id())
	// 	if err != nil {
	// 		return diag.FromErr(err)
	// 	}

	// 	_, err = instanceAPIV1.UpdatePlacementGroup(&instanceV1.UpdatePlacementGroupRequest{
	// 		Zone:             zone,
	// 		PlacementGroupID: ID,
	// 		PolicyMode:       new(instanceV1.PlacementGroupPolicyMode(d.Get("policy_mode").(string))),
	// 	}, scw.WithContext(ctx))
	// 	if err != nil {
	// 		return diag.FromErr(err)
	// 	}
	// }

	if d.HasChange("policy_type") {
		req.PolicyType = instance.PlacementGroupPolicyType(d.Get("policy_type").(string))
		hasChanged = true
	}

	if d.HasChange("tags") {
		req.Tags = types.ExpandUpdatedStringsPtr(d.Get("tags"))
		hasChanged = true
	}

	if hasChanged {
		_, err = instanceAPI.UpdatePlacementGroup(req, scw.WithContext(ctx))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return ResourceInstancePlacementGroupRead(ctx, d, m)
}

func ResourceInstancePlacementGroupDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	instanceAPI, zone, ID, err := NewAPIV2WithZoneAndID(m, d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	err = instanceAPI.DeletePlacementGroup(&instance.DeletePlacementGroupRequest{
		Zone:             zone,
		PlacementGroupID: ID,
	}, scw.WithContext(ctx))

	if err != nil && !httperrors.Is404(err) {
		return diag.FromErr(err)
	}

	return nil
}

func fetchPlacementGroupV1(ctx context.Context, d *schema.ResourceData, m any, pgID string) (*instanceV1.PlacementGroup, error) {
	instanceAPIV1, zone, err := newAPIWithZone(d, m)
	if err != nil {
		return nil, err
	}

	pgV1, err := instanceAPIV1.GetPlacementGroup(&instanceV1.GetPlacementGroupRequest{
		Zone:             zone,
		PlacementGroupID: pgID,
	}, scw.WithContext(ctx))
	if err != nil {
		return nil, err
	}

	return pgV1.PlacementGroup, nil
}

package regional

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
)

// LocalityPlanModifier suppresses diffs between bare UUIDs and regional IDs
// (e.g. "uuid" vs "fr-par/uuid").
func LocalityPlanModifier() planmodifier.String {
	return localityPlanModifier{}
}

type localityPlanModifier struct{}

func (m localityPlanModifier) Description(_ context.Context) string {
	return "Suppresses diffs between bare UUIDs and regional IDs, " +
		"and forces replacement when the region changes."
}

func (m localityPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m localityPlanModifier) PlanModifyString(
	_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() {
		return
	}

	if req.PlanValue.IsNull() {
		return
	}

	stateID := locality.ExpandID(req.StateValue.ValueString())
	planID := locality.ExpandID(req.PlanValue.ValueString())

	if stateID == planID {
		resp.PlanValue = req.StateValue
	}

	// Force replacement when both sides have regions and regions differ
	stateHasRegion := strings.Contains(req.StateValue.ValueString(), "/")
	planHasRegion := strings.Contains(req.PlanValue.ValueString(), "/")

	if stateHasRegion && planHasRegion {
		stateRegion := ExpandID(req.StateValue.ValueString()).Region
		planRegion := ExpandID(req.PlanValue.ValueString()).Region

		if stateRegion != planRegion {
			resp.RequiresReplace = true
		}
	}
}

// LocalitySetPlanModifier suppresses diffs on a set of IDs when both sides
// reference the same UUIDs, regardless of the region prefix
func LocalitySetPlanModifier() planmodifier.Set {
	return localitySetPlanModifier{}
}

type localitySetPlanModifier struct{}

func (m localitySetPlanModifier) Description(_ context.Context) string {
	return "Suppresses diffs between sets of bare UUIDs and regional IDs."
}

func (m localitySetPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m localitySetPlanModifier) PlanModifySet(
	ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse,
) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}

	stateIDs, diags := locality.ExpandFrameworkIDs(ctx, req.StateValue)
	if diags.HasError() {
		return
	}

	// Fails when some elements are still unknown, in which case there is nothing to suppress
	planIDs, diags := locality.ExpandFrameworkIDs(ctx, req.PlanValue)
	if diags.HasError() {
		return
	}

	if len(stateIDs) != len(planIDs) {
		return
	}

	inState := make(map[string]struct{}, len(stateIDs))
	for _, id := range stateIDs {
		inState[id] = struct{}{}
	}

	for _, id := range planIDs {
		if _, ok := inState[id]; !ok {
			return
		}
	}

	resp.PlanValue = req.StateValue
}

// LocalityRemovePlanModifier suppresses the regional prefix.
func LocalityRemovePlanModifier() planmodifier.String {
	return localityRemovePlanModifier{}
}

type localityRemovePlanModifier struct{}

func (m localityRemovePlanModifier) Description(_ context.Context) string {
	return "Suppresses the regional prefix"
}

func (m localityRemovePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m localityRemovePlanModifier) PlanModifyString(
	_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() {
		return
	}

	if req.PlanValue.IsNull() {
		return
	}

	planID := locality.ExpandID(req.PlanValue.ValueString())

	resp.PlanValue = types.StringValue(planID)

}

// localityExtendedPlanModifer prevents changing the ID format when none of the ID
// components (region, UUID, secondary UUID) changed for IDs with the format
// `"{region}/{UUID}[/{secondary UUID}]"`. Contrarily to localityPlanModifier,
// this modifier does not compare the IDs themselves but the fields values
// between the plan and the state.
func LocalityExtendedPlanModifier(uuidFieldName, secondaryUUIDFieldName string) planmodifier.String {
	return localityExtendedPlanModifier{
		UUIDFieldName:          uuidFieldName,
		SecondaryUUIDFieldName: secondaryUUIDFieldName,
	}
}

type localityExtendedPlanModifier struct {
	UUIDFieldName          string
	SecondaryUUIDFieldName string
}

func (localityExtendedPlanModifier) Description(_ context.Context) string {
	return "Keeps the prior ID unless the region, UUID or secondary UUID changes."
}

func (localityExtendedPlanModifier) MarkdownDescription(_ context.Context) string {
	return "Keeps the prior ID unless the region, UUID or secondary UUID changes."
}

func (pm localityExtendedPlanModifier) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() {
		return
	}

	var planSecondUUID, stateSecondUUID types.String
	if req.Plan.GetAttribute(ctx, path.Root(pm.SecondaryUUIDFieldName), &planSecondUUID).HasError() ||
		req.State.GetAttribute(ctx, path.Root(pm.SecondaryUUIDFieldName), &stateSecondUUID).HasError() {
		return
	}

	var planUUID, stateUUID types.String
	if req.Plan.GetAttribute(ctx, path.Root(pm.UUIDFieldName), &planUUID).HasError() ||
		req.State.GetAttribute(ctx, path.Root(pm.UUIDFieldName), &stateUUID).HasError() {
		return
	}

	var planRegion, stateRegion types.String
	// We can hardcode "region" here because this is the "regional" package
	if req.Plan.GetAttribute(ctx, path.Root("region"), &planRegion).HasError() ||
		req.State.GetAttribute(ctx, path.Root("region"), &stateRegion).HasError() {
		return
	}

	if ShouldKeepID(planSecondUUID, stateSecondUUID, planUUID, stateUUID, planRegion, stateRegion) {
		resp.PlanValue = req.StateValue
	}
}

// shouldKeepID reports whether the resource ID can be carried over from
// the prior state into the plan.
func ShouldKeepID(
	planSecondUUID, stateSecondUUID, planUUID, stateUUID, planRegion, stateRegion types.String,
) bool {
	if planSecondUUID.IsUnknown() || !planSecondUUID.Equal(stateSecondUUID) {
		return false
	}

	if planUUID.IsUnknown() || planUUID.IsNull() ||
		stateUUID.IsUnknown() || stateUUID.IsNull() {
		return false
	}

	if locality.ExpandID(planUUID.ValueString()) != locality.ExpandID(stateUUID.ValueString()) {
		return false
	}

	// region is Optional+Computed with UseStateForUnknown: when the config omits
	// it, the raw plan value is unknown but it's correct behaviour and should not
	// force new.
	if !planRegion.IsUnknown() && !planRegion.IsNull() && !planRegion.Equal(stateRegion) {
		return false
	}

	return true
}

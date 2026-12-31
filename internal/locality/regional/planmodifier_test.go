package regional_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
)

func TestLocalityPlanModifier_PlanModifyString(t *testing.T) {
	m := regional.LocalityPlanModifier()

	cases := []struct {
		stateValue    types.String
		planValue     types.String
		wantPlanValue types.String
		name          string
		wantReplace   bool
		wantUnchanged bool
	}{
		{
			// Same UUID, bare in config vs regionalized in state → suppress diff.
			name:          "same UUID with/without region prefix suppresses diff",
			stateValue:    types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			planValue:     types.StringValue("11111111-1111-1111-1111-111111111111"),
			wantReplace:   false,
			wantPlanValue: types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
		},
		{
			// Different UUID → no suppression (RequiresReplaceIfConfigured handles it).
			name:          "different UUID does not suppress",
			stateValue:    types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			planValue:     types.StringValue("fr-par/22222222-2222-2222-2222-222222222222"),
			wantReplace:   false,
			wantUnchanged: true,
		},
		{
			// null state → no-op (let other plan modifiers handle).
			name:          "null state is no-op",
			stateValue:    types.StringNull(),
			planValue:     types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			wantReplace:   false,
			wantUnchanged: true,
		},
		{
			// null plan → no-op.
			name:          "null plan is no-op",
			stateValue:    types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			planValue:     types.StringNull(),
			wantReplace:   false,
			wantUnchanged: true,
		},
		{
			// Both null → no-op.
			name:          "both null is a no-op",
			stateValue:    types.StringNull(),
			planValue:     types.StringNull(),
			wantReplace:   false,
			wantUnchanged: true,
		},
		{
			// Same regionalized value on both sides → suppress diff, keep state.
			name:          "identical regional values suppress diff",
			stateValue:    types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			planValue:     types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			wantReplace:   false,
			wantPlanValue: types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
		},
		{
			// Different regions, same UUID → suppressed. UUID is the real key
			// identity; the region prefix is just locality context.
			name:          "different region same UUID suppresses diff",
			stateValue:    types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
			planValue:     types.StringValue("nl-ams/11111111-1111-1111-1111-111111111111"),
			wantReplace:   true,
			wantPlanValue: types.StringValue("fr-par/11111111-1111-1111-1111-111111111111"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{
				StateValue: tc.stateValue,
				PlanValue:  tc.planValue,
			}
			resp := &planmodifier.StringResponse{
				PlanValue: tc.planValue,
			}

			m.PlanModifyString(t.Context(), req, resp)

			if resp.RequiresReplace != tc.wantReplace {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, tc.wantReplace)
			}

			if resp.Diagnostics.HasError() {
				t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
			}

			switch {
			case !tc.wantPlanValue.IsNull():
				if resp.PlanValue != tc.wantPlanValue {
					t.Errorf("PlanValue = %q, want %q", resp.PlanValue, tc.wantPlanValue)
				}
			case tc.wantUnchanged:
				if resp.PlanValue != tc.planValue {
					t.Errorf("PlanValue = %q, want unchanged %q", resp.PlanValue, tc.planValue)
				}
			}
		})
	}
}

func TestLocalitySetPlanModifier_PlanModifySet(t *testing.T) {
	m := regional.LocalitySetPlanModifier()

	const (
		uuid1 = "11111111-1111-1111-1111-111111111111"
		uuid2 = "22222222-2222-2222-2222-222222222222"
	)

	set := func(ids ...string) types.Set {
		return types.SetValueMust(types.StringType, func() []attr.Value {
			values := make([]attr.Value, len(ids))
			for i, id := range ids {
				values[i] = types.StringValue(id)
			}

			return values
		}())
	}

	cases := []struct {
		stateValue  types.Set
		planValue   types.Set
		name        string
		wantPlanSet types.Set
	}{
		{
			name:        "same UUIDs with/without region prefix suppresses diff",
			stateValue:  set("fr-par/"+uuid1, "fr-par/"+uuid2),
			planValue:   set(uuid2, uuid1),
			wantPlanSet: set("fr-par/"+uuid1, "fr-par/"+uuid2),
		},
		{
			name:        "added UUID does not suppress",
			stateValue:  set("fr-par/" + uuid1),
			planValue:   set(uuid1, uuid2),
			wantPlanSet: set(uuid1, uuid2),
		},
		{
			name:        "different UUID does not suppress",
			stateValue:  set("fr-par/" + uuid1),
			planValue:   set(uuid2),
			wantPlanSet: set(uuid2),
		},
		{
			name:        "null state is no-op",
			stateValue:  types.SetNull(types.StringType),
			planValue:   set(uuid1),
			wantPlanSet: set(uuid1),
		},
		{
			name:        "unknown plan is no-op",
			stateValue:  set("fr-par/" + uuid1),
			planValue:   types.SetUnknown(types.StringType),
			wantPlanSet: types.SetUnknown(types.StringType),
		},
		{
			name:        "unknown element is no-op",
			stateValue:  set("fr-par/" + uuid1),
			planValue:   types.SetValueMust(types.StringType, []attr.Value{types.StringUnknown()}),
			wantPlanSet: types.SetValueMust(types.StringType, []attr.Value{types.StringUnknown()}),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.SetRequest{
				StateValue: tc.stateValue,
				PlanValue:  tc.planValue,
			}
			resp := &planmodifier.SetResponse{
				PlanValue: tc.planValue,
			}

			m.PlanModifySet(t.Context(), req, resp)

			if resp.Diagnostics.HasError() {
				t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
			}

			if !resp.PlanValue.Equal(tc.wantPlanSet) {
				t.Errorf("PlanValue = %s, want %s", resp.PlanValue, tc.wantPlanSet)
			}
		})
	}
}

// TestShouldKeepID uses examples with Object Bucket ACL IDs.
func TestShouldKeepID(t *testing.T) {
	cases := []struct {
		name                    string
		planACL, stateACL       types.String
		planBucket, stateBucket types.String
		planRegion, stateRegion types.String
		wantKeep                bool
	}{
		{
			name:        "acl, bucket and region unchanged keeps prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    true,
		},
		{
			name:        "acl changed does not keep prior ID",
			planACL:     types.StringValue("public-read"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
		{
			name:        "bucket changed does not keep prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("fr-par/bucket-b"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
		{
			name:        "region changed does not keep prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("nl-ams"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
		{
			name:        "unknown planned region (region omitted from config) keeps prior ID",
			planACL:     types.StringValue("public-read"),
			stateACL:    types.StringValue("public-read"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("nl-ams/bucket-a"),
			planRegion:  types.StringUnknown(),
			stateRegion: types.StringValue("nl-ams"),
			wantKeep:    true,
		},
		{
			name:        "null planned region keeps prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringNull(),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    true,
		},
		{
			name:        "unknown acl does not keep prior ID",
			planACL:     types.StringUnknown(),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringValue("bucket-a"),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
		{
			name:        "unknown bucket does not keep prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringUnknown(),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
		{
			name:        "null bucket does not keep prior ID",
			planACL:     types.StringValue("private"),
			stateACL:    types.StringValue("private"),
			planBucket:  types.StringNull(),
			stateBucket: types.StringValue("fr-par/bucket-a"),
			planRegion:  types.StringValue("fr-par"),
			stateRegion: types.StringValue("fr-par"),
			wantKeep:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := regional.ShouldKeepID(
				tc.planACL, tc.stateACL, tc.planBucket, tc.stateBucket, tc.planRegion, tc.stateRegion,
			)
			if got != tc.wantKeep {
				t.Errorf("shouldKeepBucketACLID() = %v, want %v", got, tc.wantKeep)
			}
		})
	}
}

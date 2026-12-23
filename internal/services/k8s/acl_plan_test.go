package k8s_test

import (
	"slices"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/k8s"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestACL_PlanKeepsUnchangedRules checks that changing one rule leaves the other rules identical in the plan,
// whether or not the optional attributes are set in the configuration.
func TestACL_PlanKeepsUnchangedRules(t *testing.T) {
	const (
		resourceType = "scaleway_k8s_acl"
		clusterID    = "fr-par/11111111-1111-1111-1111-111111111111"
	)

	aclResource := k8s.ResourceACL()
	server := schema.NewGRPCProviderServer(&schema.Provider{
		ResourcesMap: map[string]*schema.Resource{resourceType: aclResource},
	})
	resourceSchema := aclResource.CoreConfigSchema()

	null := cty.NullVal(cty.String)
	rule := func(ip, description, scalewayRanges, id cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{
			"ip":              ip,
			"description":     description,
			"scaleway_ranges": scalewayRanges,
			"id":              id,
			"srn":             id,
		})
	}
	state := func(rules ...cty.Value) cty.Value {
		value, err := resourceSchema.CoerceValue(cty.ObjectVal(map[string]cty.Value{
			"id":            cty.StringVal(clusterID),
			"cluster_id":    cty.StringVal(clusterID),
			"region":        cty.StringVal("fr-par"),
			"no_ip_allowed": cty.False,
			"acl_rules":     cty.SetVal(rules),
		}))
		require.NoError(t, err)

		return value
	}
	encode := func(value cty.Value) *tfprotov5.DynamicValue {
		encoded, err := msgpack.Marshal(value, resourceSchema.ImpliedType())
		require.NoError(t, err)

		return &tfprotov5.DynamicValue{MsgPack: encoded}
	}

	unchangedRules := []cty.Value{
		rule(cty.StringVal("1.2.3.4/32"), cty.StringVal("Described rule"), cty.False, cty.StringVal("rule-1")),
		rule(cty.StringVal("1.2.3.5/32"), cty.StringVal(""), cty.False, cty.StringVal("rule-2")),
		rule(cty.StringVal(""), cty.StringVal("Scaleway ranges"), cty.True, cty.StringVal("rule-3")),
	}
	prior := state(slices.Concat(unchangedRules, []cty.Value{
		rule(cty.StringVal("1.2.3.6/32"), cty.StringVal("Before"), cty.False, cty.StringVal("rule-4")),
	})...)
	config := state(
		rule(cty.StringVal("1.2.3.4/32"), cty.StringVal("Described rule"), cty.NullVal(cty.Bool), null),
		rule(cty.StringVal("1.2.3.5/32"), null, cty.NullVal(cty.Bool), null),
		rule(null, cty.StringVal("Scaleway ranges"), cty.True, null),
		rule(cty.StringVal("1.2.3.6/32"), cty.StringVal("After"), cty.NullVal(cty.Bool), null),
	)

	resp, err := server.PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{
		TypeName:         resourceType,
		PriorState:       encode(prior),
		ProposedNewState: encode(config),
		Config:           encode(config),
	})
	require.NoError(t, err)
	require.Empty(t, resp.Diagnostics)

	planned, err := msgpack.Unmarshal(resp.PlannedState.MsgPack, resourceSchema.ImpliedType())
	require.NoError(t, err)

	plannedRules := planned.GetAttr("acl_rules").AsValueSlice()
	assert.Len(t, plannedRules, 4)

	for _, unchanged := range unchangedRules {
		assert.True(t, slices.ContainsFunc(plannedRules, unchanged.RawEquals),
			"rule %s should be unchanged in the plan", unchanged.GetAttr("id").AsString())
	}

	assert.True(t, slices.ContainsFunc(plannedRules, func(plannedRule cty.Value) bool {
		return plannedRule.GetAttr("description").RawEquals(cty.StringVal("After"))
	}), "the changed rule should have its new description in the plan")
}

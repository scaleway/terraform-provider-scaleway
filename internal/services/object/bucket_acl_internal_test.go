package object

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestShouldPopulateAccessControlPolicy(t *testing.T) {
	accessControlPolicyList := types.ListValueMust(bucketACLAccessControlPolicyObjectType(), []attr.Value{})
	nullAccessControlPolicyList := types.ListNull(bucketACLAccessControlPolicyObjectType())

	cases := []struct {
		name                     string
		stateAccessControlPolicy types.List
		acl                      string
		wantPopulate             bool
	}{
		{
			name:                     "access_control_policy configured keeps the block",
			stateAccessControlPolicy: accessControlPolicyList,
			acl:                      "",
			wantPopulate:             true,
		},
		{
			name:                     "imported access_control_policy resource populates the block",
			stateAccessControlPolicy: nullAccessControlPolicyList,
			acl:                      "",
			wantPopulate:             true,
		},
		{
			name:                     "created acl-only resource does not populate the block",
			stateAccessControlPolicy: nullAccessControlPolicyList,
			acl:                      "private",
			wantPopulate:             false,
		},
		{
			name:                     "imported acl-only resource does not populate the block",
			stateAccessControlPolicy: nullAccessControlPolicyList,
			acl:                      "public-read",
			wantPopulate:             false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldPopulateAccessControlPolicy(tc.stateAccessControlPolicy, tc.acl)
			if got != tc.wantPopulate {
				t.Errorf("shouldPopulateAccessControlPolicy() = %v, want %v", got, tc.wantPopulate)
			}
		})
	}
}

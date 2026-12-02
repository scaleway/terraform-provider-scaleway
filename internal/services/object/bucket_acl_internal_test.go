package object

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestShouldKeepBucketACLID(t *testing.T) {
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
			got := shouldKeepBucketACLID(
				tc.planACL, tc.stateACL, tc.planBucket, tc.stateBucket, tc.planRegion, tc.stateRegion,
			)
			if got != tc.wantKeep {
				t.Errorf("shouldKeepBucketACLID() = %v, want %v", got, tc.wantKeep)
			}
		})
	}
}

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

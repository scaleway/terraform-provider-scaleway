package object

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseBucketPolicyStatementID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name              string
		id                string
		expectedRegion    scw.Region
		expectedBucket    string
		expectedSid       string
		expectedProjectID string
		expectError       bool
	}{
		{
			name:           "regional ID",
			id:             "fr-par/my-bucket/app1_ro",
			expectedRegion: scw.RegionFrPar,
			expectedBucket: "my-bucket",
			expectedSid:    "app1_ro",
		},
		{
			name:              "regional ID with project",
			id:                "nl-ams/my-bucket/app1_ro@11111111-1111-1111-1111-111111111111",
			expectedRegion:    scw.RegionNlAms,
			expectedBucket:    "my-bucket",
			expectedSid:       "app1_ro",
			expectedProjectID: "11111111-1111-1111-1111-111111111111",
		},
		{
			name:           "Sid containing a slash",
			id:             "fr-par/my-bucket/team/app1_ro",
			expectedRegion: scw.RegionFrPar,
			expectedBucket: "my-bucket",
			expectedSid:    "team/app1_ro",
		},
		{
			name:           "Sid containing an at sign",
			id:             "fr-par/my-bucket/foo@bar",
			expectedRegion: scw.RegionFrPar,
			expectedBucket: "my-bucket",
			expectedSid:    "foo@bar",
		},
		{
			name:              "Sid containing an at sign with project",
			id:                "fr-par/my-bucket/foo@bar@11111111-1111-1111-1111-111111111111",
			expectedRegion:    scw.RegionFrPar,
			expectedBucket:    "my-bucket",
			expectedSid:       "foo@bar",
			expectedProjectID: "11111111-1111-1111-1111-111111111111",
		},
		{
			name:        "missing Sid",
			id:          "fr-par/my-bucket",
			expectError: true,
		},
		{
			name:        "invalid region",
			id:          "invalid/my-bucket/app1_ro",
			expectError: true,
		},
		{
			name:        "empty ID",
			id:          "",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			target, err := parseBucketPolicyStatementID(tt.id)
			if tt.expectError {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expectedRegion, target.Region)
			assert.Equal(t, tt.expectedBucket, target.Bucket)
			assert.Equal(t, tt.expectedSid, target.Sid)
			assert.Equal(t, tt.expectedProjectID, target.ProjectID)
		})
	}
}

func TestPolicyDocumentAddAndRemoveStatement(t *testing.T) {
	t.Parallel()

	statement, sid, err := parseStatementAndSid(`{"Sid":"app1_ro","Effect":"Allow"}`)
	require.NoError(t, err)
	assert.Equal(t, "app1_ro", sid)

	doc := newBucketPolicyDocument("my-bucket")
	doc.Statements = append(doc.Statements, statement)

	policy, err := doc.toJSON()
	require.NoError(t, err)

	parsed, err := parseBucketPolicyDocument(policy)
	require.NoError(t, err)
	assert.Equal(t, bucketPolicyStatementDefaultVersion, parsed.Version)
	assert.Equal(t, "my-bucket", parsed.ID)
	require.Len(t, parsed.Statements, 1)
	assert.True(t, parsed.hasStatement(sid))

	parsed.removeStatement(sid)
	assert.Empty(t, parsed.Statements)
}

func TestParseStatementAndSidRejectsEmptySid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		statement   string
		expectedSid string
		wantErr     string
	}{
		{
			name:        "valid statement",
			statement:   `{"Sid":"app1_ro","Effect":"Allow"}`,
			expectedSid: "app1_ro",
		},
		{
			name:      "missing Sid",
			statement: `{"Effect":"Allow"}`,
			wantErr:   "non-empty Sid",
		},
		{
			name:      "empty Sid",
			statement: `{"Sid":"","Effect":"Allow"}`,
			wantErr:   "non-empty Sid",
		},
		{
			name:      "non-string Sid",
			statement: `{"Sid":123,"Effect":"Allow"}`,
			wantErr:   "non-empty Sid",
		},
		{
			name:      "non-JSON statement",
			statement: `not-json`,
			wantErr:   "not valid JSON",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, sid, err := parseStatementAndSid(tt.statement)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expectedSid, sid)
		})
	}
}

func TestPolicyDocumentPreservesExistingFields(t *testing.T) {
	t.Parallel()

	doc, err := parseBucketPolicyDocument(`{
		"Version": "2023-04-17",
		"Id": "existing",
		"CustomField": "kept",
		"Statement": [{"Sid":"app1_ro","Effect":"Allow"}]
	}`)
	require.NoError(t, err)

	statement, _, err := parseStatementAndSid(`{"Sid":"app2_rw","Effect":"Allow"}`)
	require.NoError(t, err)

	doc.Statements = append(doc.Statements, statement)

	policy, err := doc.toJSON()
	require.NoError(t, err)

	parsed, err := parseBucketPolicyDocument(policy)
	require.NoError(t, err)
	assert.Equal(t, "existing", parsed.ID)
	assert.Equal(t, "kept", parsed.raw["CustomField"])
	assert.Len(t, parsed.Statements, 2)
}

func TestExistingStatementMatches(t *testing.T) {
	t.Parallel()

	existing := map[string]any{
		"Sid":       "app1_ro",
		"Effect":    "Allow",
		"Action":    []any{"s3:GetObject", "s3:ListBucket"},
		"Resource":  []any{"bucket", "bucket/*"},
		"Principal": map[string]any{"SCW": "application_id:app1"},
	}

	assert.True(t, existingStatementMatches(
		existing,
		`{"Sid":"app1_ro","Effect":"Allow","Action":["s3:ListBucket","s3:GetObject"],"Resource":["bucket","bucket/*"],"Principal":{"SCW":["application_id:app1"]}}`,
	))
	assert.False(t, existingStatementMatches(
		existing,
		`{"Sid":"app1_ro","Effect":"Deny","Action":["s3:ListBucket","s3:GetObject"],"Resource":["bucket","bucket/*"],"Principal":{"SCW":["application_id:app1"]}}`,
	))
	assert.False(t, existingStatementMatches(existing, `not-json`))
}

func TestBucketPolicyStatementsEquivalent(t *testing.T) {
	t.Parallel()

	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"app1_ro","Effect":"Allow","Action":["s3:GetObject"]}`,
		"{\n  \"Action\": [\"s3:GetObject\"],\n  \"Effect\": \"Allow\",\n  \"Sid\": \"app1_ro\"\n}",
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"app1_ro","Effect":"Allow","Action":["s3:ListBucket","s3:GetObject"],"Resource":["bucket","bucket/*"]}`,
		`{"Sid":"app1_ro","Effect":"Allow","Action":["s3:GetObject","s3:ListBucket"],"Resource":["bucket/*","bucket"]}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"app1_ro","Effect":"Allow","Action":["s3:PutObject"],"Resource":["bucket/*"],"Principal":{"SCW":["application_id:app1"]}}`,
		`{"Sid":"app1_ro","Effect":"Allow","Action":"s3:PutObject","Resource":"bucket/*","Principal":{"SCW":"application_id:app1"}}`,
	))
	assert.False(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"app1_ro","Effect":"Allow"}`,
		`{"Sid":"app1_ro","Effect":"Deny"}`,
	))
	assert.False(t, bucketPolicyStatementsEquivalent(`not-json`, `{}`))
}

func TestBucketPolicyStatementReadFindsSidEndingWithUUID(t *testing.T) {
	t.Parallel()

	sid := "svc@11111111-1111-1111-1111-111111111111"
	bucket := "my-bucket"

	// Statement
	doc, err := parseBucketPolicyDocument(fmt.Sprintf(
		`{"Version":"2023-04-17","Statement":[{"Sid":%q,"Effect":"Allow"}]}`, sid,
	))
	require.NoError(t, err)

	// State
	r := &BucketPolicyStatementResource{}
	target, err := r.resolveStatementTarget(t.Context(), &bucketPolicyStatementResourceModel{
		ID:        types.StringValue(regional.NewIDString(scw.RegionFrPar, bucket) + "/" + sid),
		Statement: types.StringValue(fmt.Sprintf(`{"Sid":%q,"Effect":"Allow"}`, sid)),
	})
	require.NoError(t, err)

	// Make sure the statement is found in document using the State's Sid
	if _, found := doc.findStatement(target.Sid); !found {
		t.Fatalf(
			"Read would remove the resource from state: no statement with Sid %q found (resolved Sid is %q)",
			sid, target.Sid,
		)
	}

	assert.Equal(t, "11111111-1111-1111-1111-111111111111", target.ProjectID)
}

func TestBucketPolicyStatementProjectFromStateSid(t *testing.T) {
	t.Parallel()

	// Check that the state is authoritative on the project ID's value
	const (
		stateSuffix  = "22222222-2222-2222-2222-222222222222"
		parsedSuffix = "11111111-1111-1111-1111-111111111111"
	)

	tests := []struct {
		name     string
		idSuffix string
	}{
		{
			name:     "state Sid wins over disagreeing ID suffix",
			idSuffix: parsedSuffix,
		},
		{
			name:     "project recovered when the ID has no suffix",
			idSuffix: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			id := regional.NewIDString(scw.RegionFrPar, "my-bucket") + "/svc"
			if tt.idSuffix != "" {
				id += "@" + tt.idSuffix
			}

			r := &BucketPolicyStatementResource{}
			target, err := r.resolveStatementTarget(t.Context(), &bucketPolicyStatementResourceModel{
				ID:        types.StringValue(id),
				Statement: types.StringValue(fmt.Sprintf(`{"Sid":"svc@%s","Effect":"Allow"}`, stateSuffix)),
			})
			require.NoError(t, err)

			assert.Equal(t, "svc@"+stateSuffix, target.Sid)
			assert.Equal(t, stateSuffix, target.ProjectID)
		})
	}
}

func TestBucketPolicyStatementDeleteRemovesSidEndingWithUUID(t *testing.T) {
	t.Parallel()

	sid := "svc@11111111-1111-1111-1111-111111111111"
	bucket := "my-bucket"

	doc, err := parseBucketPolicyDocument(fmt.Sprintf(
		`{"Version":"2023-04-17","Statement":[{"Sid":"AdminAccess","Effect":"Allow"},{"Sid":%q,"Effect":"Allow"}]}`,
		sid,
	))
	require.NoError(t, err)

	r := &BucketPolicyStatementResource{}
	target, err := r.resolveStatementTarget(t.Context(), &bucketPolicyStatementResourceModel{
		ID:        types.StringValue(regional.NewIDString(scw.RegionFrPar, bucket) + "/" + sid),
		Statement: types.StringValue(fmt.Sprintf(`{"Sid":%q,"Effect":"Allow"}`, sid)),
	})
	require.NoError(t, err)

	// Make sure the statement is in target
	assert.True(
		t, doc.hasStatement(target.Sid),
		"no statement with Sid %q found (resolved Sid is %q)",
		sid, target.Sid,
	)

	doc.removeStatement(target.Sid)
	assert.False(
		t, doc.hasStatement(sid),
		"statement with Sid %q must be removed by Delete",
		sid,
	)

	assert.Equal(t, "11111111-1111-1111-1111-111111111111", target.ProjectID)
}

func TestBucketPolicyStatementsEquivalentFieldLists(t *testing.T) {
	t.Parallel()

	// List element order inside a Condition is semantically irrelevant.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["logs","data"]}}}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["data","logs"]}}}`,
	))

	// A single-valued Condition list is equivalent to its scalar form.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":"logs"}}}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["logs"]}}}`,
	))

	// Action: element order and scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":["s3:GetObject","s3:ListBucket"]}`,
		`{"Sid":"s1","Effect":"Allow","Action":["s3:ListBucket","s3:GetObject"]}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:PutObject"}`,
		`{"Sid":"s1","Effect":"Allow","Action":["s3:PutObject"]}`,
	))

	// NotAction: element order and scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:*","NotAction":["s3:DeleteBucket","s3:DeleteObject"]}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:*","NotAction":["s3:DeleteObject","s3:DeleteBucket"]}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:*","NotAction":"s3:DeleteBucket"}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:*","NotAction":["s3:DeleteBucket"]}`,
	))

	// Resource: element order and scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":["bucket","bucket/*"]}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":["bucket/*","bucket"]}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":"bucket/*"}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":["bucket/*"]}`,
	))

	// NotResource: element order and scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotResource":["bucket","bucket/*"]}`,
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotResource":["bucket/*","bucket"]}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotResource":"bucket/*"}`,
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotResource":["bucket/*"]}`,
	))

	// Principal: element order and scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app2","application_id:app1"]}}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app1","application_id:app2"]}}`,
	))
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":"application_id:app1"}}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app1"]}}`,
	))

	// NotPrincipal: scalar-vs-single-element-list.
	assert.True(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotPrincipal":{"SCW":"application_id:app1"}}`,
		`{"Sid":"s1","Effect":"Deny","Action":"s3:*","NotPrincipal":{"SCW":["application_id:app1"]}}`,
	))

	// Different values are still not equivalent.
	assert.False(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":["s3:GetObject"]}`,
		`{"Sid":"s1","Effect":"Allow","Action":["s3:PutObject"]}`,
	))
	assert.False(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":"bucket/*"}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":"bucket"}`,
	))
	assert.False(t, bucketPolicyStatementsEquivalent(
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":"application_id:app1"}}`,
		`{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":"application_id:app2"}}`,
	))
}

func TestBucketPolicyStatementEquivalentPlanModifierFieldLists(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		state      string
		plan       string
		equivalent bool
	}{
		{
			name:       "Condition list order",
			state:      `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["logs","data"]}}}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["data","logs"]}}}`,
			equivalent: true,
		},
		{
			name:       "Condition scalar vs single-element list",
			state:      `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":"logs"}}}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Condition":{"StringEquals":{"s3:prefix":["logs"]}}}`,
			equivalent: true,
		},
		{
			name:       "Action and Resource list order",
			state:      `{"Sid":"s1","Effect":"Allow","Action":["s3:ListBucket","s3:GetObject"],"Resource":["bucket/*","bucket"]}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":["s3:GetObject","s3:ListBucket"],"Resource":["bucket","bucket/*"]}`,
			equivalent: true,
		},
		{
			name:       "Action and Resource scalar vs list",
			state:      `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Resource":"bucket/*"}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":["s3:GetObject"],"Resource":["bucket/*"]}`,
			equivalent: true,
		},
		{
			name:       "NotAction and NotResource list order",
			state:      `{"Sid":"s1","Effect":"Deny","NotAction":["s3:DeleteObject","s3:DeleteBucket"],"NotResource":["bucket","bucket/*"]}`,
			plan:       `{"Sid":"s1","Effect":"Deny","NotAction":["s3:DeleteBucket","s3:DeleteObject"],"NotResource":["bucket/*","bucket"]}`,
			equivalent: true,
		},
		{
			name:       "Principal and NotPrincipal scalar vs list",
			state:      `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":"application_id:app1"},"NotPrincipal":{"SCW":"application_id:app2"}}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app1"]},"NotPrincipal":{"SCW":["application_id:app2"]}}`,
			equivalent: true,
		},
		{
			name:       "Principal list order",
			state:      `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app2","application_id:app1"]}}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":"s3:GetObject","Principal":{"SCW":["application_id:app1","application_id:app2"]}}`,
			equivalent: true,
		},
		{
			name:       "different Action value",
			state:      `{"Sid":"s1","Effect":"Allow","Action":["s3:GetObject"]}`,
			plan:       `{"Sid":"s1","Effect":"Allow","Action":["s3:PutObject"]}`,
			equivalent: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Mimic the framework, which initializes the response PlanValue from
			// the request PlanValue before running the modifier.
			resp := &planmodifier.StringResponse{PlanValue: types.StringValue(tt.plan)}

			modifier := bucketPolicyStatementEquivalentPlanModifier{}
			modifier.PlanModifyString(t.Context(), planmodifier.StringRequest{
				PlanValue:  types.StringValue(tt.plan),
				StateValue: types.StringValue(tt.state),
			}, resp)

			if tt.equivalent {
				assert.True(t,
					resp.PlanValue.Equal(types.StringValue(tt.state)),
					"%s: the plan modifier must suppress the diff for an equivalent statement; "+
						"got plan value %q, expected state value %q",
					tt.name, resp.PlanValue.ValueString(), tt.state)
			} else {
				assert.True(t,
					resp.PlanValue.Equal(types.StringValue(tt.plan)),
					"%s: the plan modifier must not suppress the diff for a different statement; "+
						"got plan value %q, expected plan value %q",
					tt.name, resp.PlanValue.ValueString(), tt.plan)
			}
		})
	}
}

package object

import (
	"testing"

	"github.com/scaleway/scaleway-sdk-go/scw"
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

	statement, sid, err := parseStatementSid(`{"Sid":"app1_ro","Effect":"Allow"}`)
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

func TestPolicyDocumentPreservesExistingFields(t *testing.T) {
	t.Parallel()

	doc, err := parseBucketPolicyDocument(`{
		"Version": "2023-04-17",
		"Id": "existing",
		"CustomField": "kept",
		"Statement": [{"Sid":"app1_ro","Effect":"Allow"}]
	}`)
	require.NoError(t, err)

	statement, _, err := parseStatementSid(`{"Sid":"app2_rw","Effect":"Allow"}`)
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

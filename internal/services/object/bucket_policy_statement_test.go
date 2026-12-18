package object_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object"
	objectchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object/testfuncs"
)

func TestAccObjectBucketPolicyStatement_Basic(t *testing.T) {
	// A fixed bucket name is required: the bucket policy statements contain the
	// bucket name in their Resource field, so a random name would make the
	// recorded cassette unreplayable.
	bucketName := "tf-tests-scw-obps-basic"
	readActions := []string{"s3:ListBucket", "s3:GetObject"}
	updatedReadActions := []string{"s3:ListBucket", "s3:GetObject", "s3:GetObjectTagging"}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ErrorCheck:               object.ErrorCheck(t, EndpointsID),
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: bucketPolicyStatementConfig(bucketName, readActions, true),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.bucket", true),
					resource.TestCheckResourceAttr(
						"scaleway_object_bucket_policy_statement.read",
						"id",
						objectTestsMainRegion+"/"+bucketName+"/ReadAccess",
					),
					resource.TestCheckResourceAttr(
						"scaleway_object_bucket_policy_statement.read",
						"bucket",
						objectTestsMainRegion+"/"+bucketName,
					),
					resource.TestCheckResourceAttrPair(
						"scaleway_object_bucket_policy_statement.read",
						"region",
						"scaleway_object_bucket.bucket",
						"region",
					),
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"ReadAccess",
						"WriteAccess",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"ReadAccess",
						readActions...,
					),
				),
			},
			{
				Config: bucketPolicyStatementConfig(bucketName, updatedReadActions, true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"ReadAccess",
						"WriteAccess",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"ReadAccess",
						updatedReadActions...,
					),
				),
			},
			{
				ResourceName:            "scaleway_object_bucket_policy_statement.read",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"statement"},
			},
			{
				Config: bucketPolicyStatementConfig(bucketName, updatedReadActions, false),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"ReadAccess",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"ReadAccess",
						updatedReadActions...,
					),
				),
			},
			{
				Config:   bucketPolicyStatementConfig(bucketName, updatedReadActions, false),
				PlanOnly: true,
			},
		},
	})
}

func TestAccObjectBucketPolicyStatement_SidWithAt(t *testing.T) {
	// The Sid contains an `@`, which is also used to append an optional project
	// ID to resource IDs. This test ensures such a Sid is not misparsed.
	bucketName := "tf-tests-scw-obps-sid-at"
	actions := []string{"s3:GetObject"}
	updatedActions := []string{"s3:GetObject", "s3:GetObjectTagging"}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ErrorCheck:               object.ErrorCheck(t, EndpointsID),
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: bucketPolicyStatementSidWithAtConfig(bucketName, actions),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.bucket", true),
					resource.TestCheckResourceAttr(
						"scaleway_object_bucket_policy_statement.at",
						"id",
						objectTestsMainRegion+"/"+bucketName+"/foo@bar",
					),
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"foo@bar",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"foo@bar",
						actions...,
					),
				),
			},
			{
				Config: bucketPolicyStatementSidWithAtConfig(bucketName, updatedActions),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"foo@bar",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"foo@bar",
						updatedActions...,
					),
				),
			},
			{
				ResourceName:            "scaleway_object_bucket_policy_statement.at",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"statement"},
			},
		},
	})
}

func TestAccObjectBucketPolicyStatement_CreateIdempotent(t *testing.T) {
	// The bucket policy is seeded before applying the configuration, as if a
	// previous apply had been interrupted after writing the policy but before
	// persisting the Terraform state. Creating the same statements again must
	// succeed as a no-op.
	bucketName := "tf-tests-scw-obps-idempotent"
	readActions := []string{"s3:ListBucket", "s3:GetObject"}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ErrorCheck:               object.ErrorCheck(t, EndpointsID),
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: bucketPolicyStatementBucketOnlyConfig(bucketName),
			},
			{
				PreConfig: func() {
					seedBucketPolicy(t, tt, bucketName)
				},
				Config: bucketPolicyStatementIdempotentConfig(bucketName, readActions),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.bucket", true),
					resource.TestCheckResourceAttr(
						"scaleway_object_bucket_policy_statement.read",
						"id",
						objectTestsMainRegion+"/"+bucketName+"/ReadAccess",
					),
					testAccCheckBucketPolicyStatementSids(
						tt,
						"scaleway_object_bucket.bucket",
						"AdminAccess",
						"ReadAccess",
					),
					testAccCheckBucketPolicyStatementActions(
						tt,
						"scaleway_object_bucket.bucket",
						"ReadAccess",
						readActions...,
					),
				),
			},
			{
				Config:   bucketPolicyStatementIdempotentConfig(bucketName, readActions),
				PlanOnly: true,
			},
		},
	})
}

func seedBucketPolicy(t *testing.T, tt *acctest.TestTools, bucketName string) {
	t.Helper()

	ctx := t.Context()

	s3Client, err := object.NewS3ClientFromMeta(ctx, tt.Meta, objectTestsMainRegion)
	if err != nil {
		t.Fatalf("failed to create S3 client: %s", err)
	}

	policy := fmt.Sprintf(`{
  "Version": "2023-04-17",
  "Statement": [
    {
      "Sid": "AdminAccess",
      "Effect": "Allow",
      "Principal": {"SCW": "*"},
      "Action": ["s3:*"],
      "Resource": [%[1]q, "%[1]s/*"]
    },
    {
      "Sid": "ReadAccess",
      "Effect": "Allow",
      "Principal": {"SCW": "*"},
      "Action": ["s3:GetObject", "s3:ListBucket"],
      "Resource": [%[1]q, "%[1]s/*"]
    }
  ]
}`, bucketName)

	_, err = s3Client.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{
		Bucket: aws.String(bucketName),
		Policy: aws.String(policy),
	})
	if err != nil {
		t.Fatalf("failed to seed bucket policy: %s", err)
	}
}

const bucketPolicyStatementBucketOnlyConfigTemplate = `
resource "scaleway_object_bucket" "bucket" {
  name   = %[1]q
  region = %[2]q
}
`

const bucketPolicyStatementIdempotentConfigTemplate = `
resource "scaleway_object_bucket" "bucket" {
  name   = %[1]q
  region = %[2]q
}

resource "scaleway_object_bucket_policy_statement" "admin" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  statement = jsonencode({
    Sid       = "AdminAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = ["s3:*"]
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}

resource "scaleway_object_bucket_policy_statement" "read" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  depends_on = [scaleway_object_bucket_policy_statement.admin]

  statement = jsonencode({
    Sid       = "ReadAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = %[3]s
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}
`

func bucketPolicyStatementBucketOnlyConfig(bucketName string) string {
	return fmt.Sprintf(
		bucketPolicyStatementBucketOnlyConfigTemplate,
		bucketName,
		objectTestsMainRegion,
	)
}

func bucketPolicyStatementIdempotentConfig(bucketName string, readActions []string) string {
	encodedActions, err := json.Marshal(readActions)
	if err != nil {
		return fmt.Sprintf("%v", err)
	}

	return fmt.Sprintf(
		bucketPolicyStatementIdempotentConfigTemplate,
		bucketName,
		objectTestsMainRegion,
		string(encodedActions),
	)
}

const bucketPolicyStatementSidWithAtConfigTemplate = `
resource "scaleway_object_bucket" "bucket" {
  name   = %[1]q
  region = %[2]q
}

resource "scaleway_object_bucket_policy_statement" "admin" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  statement = jsonencode({
    Sid       = "AdminAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = ["s3:*"]
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}

resource "scaleway_object_bucket_policy_statement" "at" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  depends_on = [scaleway_object_bucket_policy_statement.admin]

  statement = jsonencode({
    Sid       = "foo@bar"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = %[3]s
    Resource = [
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}
`

func bucketPolicyStatementSidWithAtConfig(bucketName string, actions []string) string {
	encodedActions, err := json.Marshal(actions)
	if err != nil {
		return fmt.Sprintf("%v", err)
	}

	return fmt.Sprintf(
		bucketPolicyStatementSidWithAtConfigTemplate,
		bucketName,
		objectTestsMainRegion,
		string(encodedActions),
	)
}

const bucketPolicyStatementConfigTemplate = `
resource "scaleway_object_bucket" "bucket" {
  name   = %[1]q
  region = %[2]q

  tags = {
    TestName = "TestAccObjectBucketPolicyStatement_Basic"
  }
}

resource "scaleway_object_bucket_policy_statement" "admin" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  # A bucket policy is authoritative for non-owner credentials. Keep full
  # access for the credentials running the test so that the bucket resource
  # can still read its ACL and tags after the policy is created.
  statement = jsonencode({
    Sid       = "AdminAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = ["s3:*"]
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}

resource "scaleway_object_bucket_policy_statement" "read" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  depends_on = [scaleway_object_bucket_policy_statement.admin]

  statement = jsonencode({
    Sid       = "ReadAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = %[3]s
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}
%[4]s
`

const bucketPolicyStatementWriteBlockTemplate = `
resource "scaleway_object_bucket_policy_statement" "write" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[1]q

  # Chain the statements so that creation and destruction order is
  # deterministic, which keeps the recorded cassette replayable.
  depends_on = [scaleway_object_bucket_policy_statement.read]

  statement = jsonencode({
    Sid       = "WriteAccess"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = ["s3:PutObject"]
    Resource = [
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}
`

func bucketPolicyStatementConfig(bucketName string, readActions []string, withWrite bool) string {
	actions, err := json.Marshal(readActions)
	if err != nil {
		return fmt.Sprintf("%v", err)
	}

	writeBlock := ""
	if withWrite {
		writeBlock = fmt.Sprintf(bucketPolicyStatementWriteBlockTemplate, objectTestsMainRegion)
	}

	return fmt.Sprintf(
		bucketPolicyStatementConfigTemplate,
		bucketName,
		objectTestsMainRegion,
		string(actions),
		writeBlock,
	)
}

func getBucketPolicyStatements(
	ctx context.Context,
	tt *acctest.TestTools,
	state *terraform.State,
	bucketResource string,
) (map[string]map[string]any, error) {
	rs, ok := state.RootModule().Resources[bucketResource]
	if !ok {
		return nil, fmt.Errorf("not found: %s", bucketResource)
	}

	bucketName := rs.Primary.Attributes["name"]
	bucketRegion := rs.Primary.Attributes["region"]

	s3Client, err := object.NewS3ClientFromMeta(ctx, tt.Meta, bucketRegion)
	if err != nil {
		return nil, err
	}

	policy, err := s3Client.GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		return nil, fmt.Errorf("GetBucketPolicy error: %w", err)
	}

	if policy == nil || policy.Policy == nil {
		return nil, fmt.Errorf("bucket policy for %q is empty", bucketName)
	}

	var document struct {
		Statement any `json:"Statement"` //nolint:tagliatelle // S3 policy fields use PascalCase.
	}

	if err := json.Unmarshal([]byte(aws.ToString(policy.Policy)), &document); err != nil {
		return nil, fmt.Errorf("failed to parse bucket policy: %w", err)
	}

	var rawStatements []map[string]any

	switch statements := document.Statement.(type) {
	case []any:
		for _, rawStatement := range statements {
			statement, ok := rawStatement.(map[string]any)
			if !ok {
				return nil, errors.New("bucket policy contains an invalid statement")
			}

			rawStatements = append(rawStatements, statement)
		}
	case map[string]any:
		rawStatements = append(rawStatements, statements)
	case nil:
	default:
		return nil, errors.New("bucket policy contains an invalid Statement field")
	}

	statements := make(map[string]map[string]any, len(rawStatements))
	for _, statement := range rawStatements {
		sid, _ := statement["Sid"].(string)
		statements[sid] = statement
	}

	return statements, nil
}

func testAccCheckBucketPolicyStatementSids(
	tt *acctest.TestTools,
	bucketResource string,
	expectedSids ...string,
) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		statements, err := getBucketPolicyStatements(context.Background(), tt, state, bucketResource)
		if err != nil {
			return err
		}

		actualSids := make([]string, 0, len(statements))
		for sid := range statements {
			actualSids = append(actualSids, sid)
		}

		slices.Sort(actualSids)
		slices.Sort(expectedSids)

		if !slices.Equal(actualSids, expectedSids) {
			return fmt.Errorf("unexpected bucket policy statements: got %v, expected %v", actualSids, expectedSids)
		}

		return nil
	}
}

func bucketPolicyStatementActions(statement map[string]any) ([]string, error) {
	switch rawActions := statement["Action"].(type) {
	case string:
		return []string{rawActions}, nil
	case []any:
		actions := make([]string, 0, len(rawActions))

		for _, rawAction := range rawActions {
			action, ok := rawAction.(string)
			if !ok {
				return nil, errors.New("contains a non-string action")
			}

			actions = append(actions, action)
		}

		return actions, nil
	default:
		return nil, errors.New("has no Action list")
	}
}

func testAccCheckBucketPolicyStatementActions(
	tt *acctest.TestTools,
	bucketResource string,
	sid string,
	expectedActions ...string,
) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		statements, err := getBucketPolicyStatements(context.Background(), tt, state, bucketResource)
		if err != nil {
			return err
		}

		statement, ok := statements[sid]
		if !ok {
			return fmt.Errorf("bucket policy statement %q not found", sid)
		}

		actualActions, err := bucketPolicyStatementActions(statement)
		if err != nil {
			return fmt.Errorf("bucket policy statement %q: %w", sid, err)
		}

		slices.Sort(actualActions)
		slices.Sort(expectedActions)

		if !slices.Equal(actualActions, expectedActions) {
			return fmt.Errorf(
				"unexpected actions for bucket policy statement %q: got %v, expected %v",
				sid,
				actualActions,
				expectedActions,
			)
		}

		return nil
	}
}

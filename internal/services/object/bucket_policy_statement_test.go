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
		panic(err)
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

		rawActions, ok := statement["Action"].([]any)
		if !ok {
			return fmt.Errorf("bucket policy statement %q has no Action list", sid)
		}

		actualActions := make([]string, 0, len(rawActions))
		for _, rawAction := range rawActions {
			action, ok := rawAction.(string)
			if !ok {
				return fmt.Errorf("bucket policy statement %q contains a non-string action", sid)
			}

			actualActions = append(actualActions, action)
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

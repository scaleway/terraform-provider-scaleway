package object_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object"
	objectchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object/testfuncs"
)

func TestAccDataSourceObjectBucketPolicyStatement_Basic(t *testing.T) {
	bucketName := "tf-tests-scw-obps-ds-basic"
	actions := []string{"s3:ListBucket", "s3:GetObject"}
	updatedActions := []string{"s3:ListBucket", "s3:GetObject", "s3:GetObjectTagging"}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	dataSourceName := "data.scaleway_object_bucket_policy_statement.selected"

	resource.ParallelTest(t, resource.TestCase{
		ErrorCheck:               object.ErrorCheck(t, EndpointsID),
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: dataSourceBucketPolicyStatementConfig(bucketName, actions),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.bucket", true),
					resource.TestCheckResourceAttr(
						dataSourceName,
						"id",
						objectTestsMainRegion+"/"+bucketName+"/app1_ro",
					),
					resource.TestCheckResourceAttr(
						dataSourceName,
						"bucket",
						objectTestsMainRegion+"/"+bucketName,
					),
					resource.TestCheckResourceAttr(dataSourceName, "sid", "app1_ro"),
					resource.TestCheckResourceAttrPair(
						dataSourceName,
						"region",
						"scaleway_object_bucket.bucket",
						"region",
					),
					testAccCheckDataSourceBucketPolicyStatementActions(dataSourceName, actions...),
				),
			},
			{
				Config: dataSourceBucketPolicyStatementConfig(bucketName, updatedActions),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDataSourceBucketPolicyStatementActions(dataSourceName, updatedActions...),
				),
			},
			{
				Config:   dataSourceBucketPolicyStatementConfig(bucketName, updatedActions),
				PlanOnly: true,
			},
		},
	})
}

func dataSourceBucketPolicyStatementConfig(bucketName string, actions []string) string {
	encodedActions, err := json.Marshal(actions)
	if err != nil {
		return fmt.Sprintf("%v", err)
	}

	return fmt.Sprintf(`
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

resource "scaleway_object_bucket_policy_statement" "app1" {
  bucket = scaleway_object_bucket.bucket.id
  region = %[2]q

  depends_on = [scaleway_object_bucket_policy_statement.admin]

  statement = jsonencode({
    Sid       = "app1_ro"
    Effect    = "Allow"
    Principal = { SCW = "*" }
    Action    = %[3]s
    Resource = [
      scaleway_object_bucket.bucket.name,
      "${scaleway_object_bucket.bucket.name}/*",
    ]
  })
}

data "scaleway_object_bucket_policy_statement" "selected" {
  bucket = scaleway_object_bucket.bucket.id
  sid    = "app1_ro"

  depends_on = [scaleway_object_bucket_policy_statement.app1]
}
`, bucketName, objectTestsMainRegion, string(encodedActions))
}

func testAccCheckDataSourceBucketPolicyStatementActions(
	n string,
	expectedActions ...string,
) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ds, ok := state.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("not found: %s", n)
		}

		var statement map[string]any
		if err := json.Unmarshal([]byte(ds.Primary.Attributes["statement"]), &statement); err != nil {
			return fmt.Errorf("failed to parse statement from %s: %w", n, err)
		}

		actualActions, err := bucketPolicyStatementActions(statement)
		if err != nil {
			return fmt.Errorf("statement from %s %w", n, err)
		}

		slices.Sort(actualActions)
		slices.Sort(expectedActions)

		if !slices.Equal(actualActions, expectedActions) {
			return fmt.Errorf(
				"unexpected actions for statement from %s: got %v, expected %v",
				n,
				actualActions,
				expectedActions,
			)
		}

		return nil
	}
}

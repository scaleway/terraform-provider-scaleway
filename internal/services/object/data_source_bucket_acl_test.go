package object_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object"
	objectchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/object/testfuncs"
)

func TestAccDataSourceObjectBucketACL_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	bucketName := sdkacctest.RandomWithPrefix("tf-tests-scw-object-acl-ds-basic")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_object_bucket" "main" {
						name = "%[1]s"
						region = "%[2]s"
					}

					resource "scaleway_object_bucket_acl" "main" {
						bucket = scaleway_object_bucket.main.id
						acl = "private"
					}

					data "scaleway_object_bucket_acl" "selected" {
						bucket = scaleway_object_bucket_acl.main.bucket
					}
				`, bucketName, objectTestsMainRegion),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.main", true),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "bucket", fmt.Sprintf("%s/%s", objectTestsMainRegion, bucketName)),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "region", objectTestsMainRegion),
					resource.TestCheckResourceAttrSet("data.scaleway_object_bucket_acl.selected", "id"),
					resource.TestCheckResourceAttrSet("data.scaleway_object_bucket_acl.selected", "project_id"),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "access_control_policy.#", "1"),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.grant.#", "1"),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.grant.0.permission", "FULL_CONTROL"),
					resource.TestCheckResourceAttrSet("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.grant.0.grantee.0.id"),
					resource.TestCheckResourceAttrSet("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.owner.0.id"),
					testAccCheckDataSourceBucketACL(tt, "data.scaleway_object_bucket_acl.selected", "private"),
				),
			},
		},
	})
}

func TestAccDataSourceObjectBucketACL_Grantee(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	bucketName := sdkacctest.RandomWithPrefix("tf-tests-scw-object-acl-ds-grantee")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             objectchecks.IsBucketDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_object_bucket" "main" {
						name = "%[1]s"
						region = "%[2]s"
					}

					resource "scaleway_object_bucket_acl" "main" {
						bucket = scaleway_object_bucket.main.id
						access_control_policy {
							grant {
								grantee {
									id   = scaleway_object_bucket.main.project_id
									type = "CanonicalUser"
								}
								permission = "FULL_CONTROL"
							}

							grant {
								grantee {
									uri  = "%[3]s"
									type = "Group"
								}
								permission = "READ_ACP"
							}

							grant {
								grantee {
									uri  = "%[4]s"
									type = "Group"
								}
								permission = "READ"
							}

							owner {
								id = scaleway_object_bucket.main.project_id
							}
						}
					}

					data "scaleway_object_bucket_acl" "selected" {
						bucket = scaleway_object_bucket_acl.main.bucket
					}
				`, bucketName, objectTestsMainRegion, object.AuthenticatedUsersURI, object.AllUsersURI),
				Check: resource.ComposeTestCheckFunc(
					objectchecks.CheckBucketExists(tt, "scaleway_object_bucket.main", true),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "bucket", fmt.Sprintf("%s/%s", objectTestsMainRegion, bucketName)),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "region", objectTestsMainRegion),
					resource.TestCheckResourceAttrSet("data.scaleway_object_bucket_acl.selected", "id"),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "access_control_policy.#", "1"),
					resource.TestCheckResourceAttr("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.grant.#", "3"),
					resource.TestCheckResourceAttrPair("data.scaleway_object_bucket_acl.selected", "access_control_policy.0.owner.0.id", "scaleway_object_bucket.main", "project_id"),
				),
			},
		},
	})
}

// testAccCheckDataSourceBucketACL verifies that the ACL read back from the
// Object Storage API for the data source's bucket matches the expected canned
// ACL.
func testAccCheckDataSourceBucketACL(tt *acctest.TestTools, n string, expectedACL string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ctx := context.Background()

		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		regionalID := regional.ExpandID(rs.Primary.Attributes["bucket"])
		bucketRegion := regionalID.Region.String()
		bucketName := regionalID.ID

		s3Client, err := object.NewS3ClientFromMeta(ctx, tt.Meta, bucketRegion)
		if err != nil {
			return err
		}

		actualACL, err := s3Client.GetBucketAcl(ctx, &s3.GetBucketAclInput{
			Bucket: new(bucketName),
		})
		if err != nil {
			return fmt.Errorf("could not get ACL for bucket %s: %w", bucketName, err)
		}

		errs := s3ACLAreEqual(expectedACL, actualACL)
		if len(errs) > 0 {
			return fmt.Errorf("unexpected result: %w", errors.Join(errs...))
		}

		return nil
	}
}

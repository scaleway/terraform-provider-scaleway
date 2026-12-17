package audittrail_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	audittrailSDK "github.com/scaleway/scaleway-sdk-go/api/audit_trail/v1alpha1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/audittrail"
)

const exportJobResourceName = "scaleway_audit_trail_export_job.main"

const exportJobTags = `["terraform-test", "audit-trail-export-job"]`

func exportJobConfig(bucketName, jobName, prefix, tags string) string {
	return fmt.Sprintf(`
		resource "scaleway_object_bucket" "main" {
		  name          = "%s"
		  force_destroy = true
		}

		resource "scaleway_audit_trail_export_job" "main" {
		  name = "%s"

		  s3 = {
		    bucket     = scaleway_object_bucket.main.name
		    region     = scaleway_object_bucket.main.region
		    project_id = scaleway_object_bucket.main.project_id
		    prefix     = "%s"
		  }

		  tags = %s
		}
	`, bucketName, jobName, prefix, tags)
}

func TestAccAuditTrailExportJob_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	bucketName := "test-acc-audit-trail-export-job"
	jobName := "test-acc-audit-trail-export-job"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkExportJobDestroyed(tt),
		Steps: []resource.TestStep{
			{
				// Rejected before any API call: no interaction in the cassette
				Config:      exportJobConfig(bucketName, jobName, "audit-trail", "[]"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Attribute tags list must contain at least 1 elements`),
			},
			{
				Config: exportJobConfig(bucketName, jobName, "audit-trail", exportJobTags),
				Check: resource.ComposeTestCheckFunc(
					checkExportJobExists(tt, exportJobResourceName),
					resource.TestCheckResourceAttrSet(exportJobResourceName, "id"),
					resource.TestCheckResourceAttr(exportJobResourceName, "name", jobName),
					resource.TestCheckResourceAttr(exportJobResourceName, "region", "fr-par"),
					acctest.CheckResourceAttrUUID(exportJobResourceName, "organization_id"),
					resource.TestCheckResourceAttr(exportJobResourceName, "s3.bucket", bucketName),
					resource.TestCheckResourceAttr(exportJobResourceName, "s3.region", "fr-par"),
					resource.TestCheckResourceAttr(exportJobResourceName, "s3.prefix", "audit-trail"),
					resource.TestCheckResourceAttrPair(exportJobResourceName, "s3.project_id", "scaleway_object_bucket.main", "project_id"),
					resource.TestCheckResourceAttr(exportJobResourceName, "tags.#", "2"),
					resource.TestCheckResourceAttr(exportJobResourceName, "tags.0", "terraform-test"),
					resource.TestCheckResourceAttr(exportJobResourceName, "tags.1", "audit-trail-export-job"),
					resource.TestCheckResourceAttrWith(exportJobResourceName, "srn", acctest.CheckSRN("audit-trail", "export-jobs")),
					resource.TestCheckResourceAttrSet(exportJobResourceName, "created_at"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(exportJobResourceName, map[string]knownvalue.Check{
						"id":              knownvalue.NotNull(),
						"region":          knownvalue.StringExact("fr-par"),
						"organization_id": knownvalue.NotNull(),
					}),
					statecheck.ExpectIdentityValueMatchesState(exportJobResourceName, tfjsonpath.New("organization_id")),
				},
			},
			{
				ResourceName:      exportJobResourceName,
				ImportState:       true,
				ImportStateVerify: true,
				// last_run_at and last_status move with each export run
				ImportStateVerifyIgnore: []string{"last_run_at", "last_status"},
			},
			{
				Config:          exportJobConfig(bucketName, jobName, "audit-trail", exportJobTags),
				ResourceName:    exportJobResourceName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
			{
				Config: exportJobConfig(bucketName, jobName, "audit-trail-v2", exportJobTags),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(exportJobResourceName, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					checkExportJobExists(tt, exportJobResourceName),
					resource.TestCheckResourceAttr(exportJobResourceName, "s3.prefix", "audit-trail-v2"),
				),
			},
		},
	})
}

func findExportJobFromState(tt *acctest.TestTools, rs *terraform.ResourceState) (*audittrailSDK.ExportJob, error) {
	region, id, err := regional.ParseID(rs.Primary.ID)
	if err != nil {
		return nil, err
	}

	api := audittrailSDK.NewAPI(tt.Meta.ScwClient())

	return audittrail.FindExportJob(context.Background(), api, region, rs.Primary.Attributes["organization_id"], id, "")
}

func checkExportJobExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		job, err := findExportJobFromState(tt, rs)
		if err != nil {
			return err
		}

		if job == nil {
			return fmt.Errorf("export job %s not found", rs.Primary.ID)
		}

		if job.S3 == nil || job.S3.Bucket != rs.Primary.Attributes["s3.bucket"] {
			return errors.New("export job bucket does not match the state")
		}

		return nil
	}
}

func checkExportJobDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "scaleway_audit_trail_export_job" {
				continue
			}

			job, err := findExportJobFromState(tt, rs)
			if err != nil {
				return err
			}

			if job != nil {
				return fmt.Errorf("export job %s still exists", rs.Primary.ID)
			}
		}

		return nil
	}
}

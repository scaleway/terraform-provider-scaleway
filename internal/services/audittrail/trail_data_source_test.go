package audittrail_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
)

func TestAccDataSourceTrail_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	region, orgID, projectID := acctest.GetDefaultsOrSkip(t, tt)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
						region          = "%s"

						cockpit = {
							target_project_id = "%s"
						}
					}

					data "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
						region          = "%s"

						depends_on = [scaleway_audit_trail_trail.main]
					}
				`, orgID, region, projectID, orgID, region),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "id", fmt.Sprintf("%s/%s", region, orgID)),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "cockpit.target_project_id", projectID),
				),
			},
		},
	})
}

func TestAccDataSourceTrail_WithDefaults(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	region, orgID, projectID := acctest.GetDefaultsOrSkip(t, tt)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
						region          = "%s"

						cockpit = {
							target_project_id = "%s"
						}
					}

					data "scaleway_audit_trail_trail" "main" {
						depends_on = [scaleway_audit_trail_trail.main]
					}
				`, orgID, region, projectID),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "id", fmt.Sprintf("%s/%s", region, orgID)),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "cockpit.target_project_id", projectID),
				),
			},
		},
	})
}

func TestAccDataSourceTrail_NoTrail(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	region, orgID, _ := acctest.GetDefaultsOrSkip(t, tt)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					data "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
						region          = "%s"
					}
				`, orgID, region),
				ExpectError: regexp.MustCompile("Unable to read Audit Trail trail"),
			},
		},
	})
}

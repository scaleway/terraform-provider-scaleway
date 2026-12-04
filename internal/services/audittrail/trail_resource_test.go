package audittrail_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	audit_trail "github.com/scaleway/scaleway-sdk-go/api/audit_trail/v1alpha1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	accounttestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account/testfuncs"
)

func TestAccTrailResource_Basic(t *testing.T) {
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
				`, orgID, region.String(), projectID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "id", regional.NewIDString(region, orgID)),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "cockpit.target_project_id", projectID),
				),
			},
			{
				ResourceName:      "scaleway_audit_trail_trail.main",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccTrailResource_WithDefaults(t *testing.T) {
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
						cockpit = {
							target_project_id = "%s"
						}
					}
				`, projectID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "id", regional.NewIDString(region, orgID)),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "cockpit.target_project_id", projectID),
				),
			},
		},
	})
}

func TestAccTrailResource_CockpitUpdate(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	_, orgID, projectID := acctest.GetDefaultsOrSkip(t, tt)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			checkTrailResourceDestroyed(tt),
			accounttestfuncs.IsProjectDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"

						cockpit = {
							target_project_id = "%s"
						}
					}
				`, orgID, projectID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "cockpit.target_project_id", projectID),
				),
			},
			{
				Config: fmt.Sprintf(`
					resource "scaleway_account_project" "target" {
						name = "tf-test-audit-trail-trail-target"
					}

					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"

						cockpit = {
							target_project_id = scaleway_account_project.target.id
						}
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttrPair("scaleway_audit_trail_trail.main", "cockpit.target_project_id", "scaleway_account_project.target", "id"),
				),
			},
		},
	})
}

func TestAccTrailResource_Identity(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	region, orgID, projectID := acctest.GetDefaultsOrSkip(t, tt)

	resourceName := "scaleway_audit_trail_trail.main"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"

						cockpit = {
							target_project_id = "%s"
						}
					}
				`, orgID, projectID),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, map[string]knownvalue.Check{
						"id":     knownvalue.StringExact(orgID),
						"region": knownvalue.StringExact(region.String()),
					}),
				},
			},
			{
				ResourceName:    resourceName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func checkTrailResourceDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_audit_trail_trail" {
				continue
			}

			region, organizationID, err := regional.ParseID(rs.Primary.ID)
			if err != nil {
				return err
			}

			auditTrailAPI := audit_trail.NewAPI(tt.Meta.ScwClient())

			trail, err := auditTrailAPI.GetTrail(&audit_trail.GetTrailRequest{
				Region:         region,
				OrganizationID: organizationID,
			})
			if err != nil {
				// The trail does not exist anymore when no Cockpit destination is set.
				if httperrors.Is404(err) {
					continue
				}

				return err
			}

			if trail.Cockpit != nil {
				return fmt.Errorf("Audit Trail trail (%s) still has a Cockpit destination", rs.Primary.ID)
			}
		}

		return nil
	}
}

func testAccCheckTrailResourceExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		region, organizationID, err := regional.ParseID(rs.Primary.ID)
		if err != nil {
			return err
		}

		auditTrailAPI := audit_trail.NewAPI(tt.Meta.ScwClient())

		trail, err := auditTrailAPI.GetTrail(&audit_trail.GetTrailRequest{
			Region:         region,
			OrganizationID: organizationID,
		})
		if err != nil {
			return fmt.Errorf("unable to get Audit Trail trail (%s): %w", rs.Primary.ID, err)
		}

		if trail.Cockpit == nil {
			return fmt.Errorf("Audit Trail trail (%s) has no Cockpit destination", rs.Primary.ID)
		}

		expectedTargetProjectID := rs.Primary.Attributes["cockpit.target_project_id"]
		if trail.Cockpit.TargetProjectID != expectedTargetProjectID {
			return fmt.Errorf("Audit Trail trail Cockpit target_project_id mismatch: expected %s, got %s",
				expectedTargetProjectID, trail.Cockpit.TargetProjectID)
		}

		return nil
	}
}

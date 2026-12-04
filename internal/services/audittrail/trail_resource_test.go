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
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
)

func TestAccTrailResource_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	region, regionExists := tt.Meta.ScwClient().GetDefaultRegion()
	if !regionExists {
		t.Skip("No default region found, skipping test")
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
					}
				`, orgID),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, map[string]knownvalue.Check{
						"id":     knownvalue.StringExact(orgID),
						"region": knownvalue.StringExact(region.String()),
					}),
				},
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "id", regional.NewIDString(region, orgID)),
					resource.TestCheckNoResourceAttr("scaleway_audit_trail_trail.main", "cockpit"),
				),
			},
			{
				ResourceName:      "scaleway_audit_trail_trail.main",
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithResourceIdentity,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccTrailResource_WithDefaultOrganizationID(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	_, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_audit_trail_trail" "main" {
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttrSet("scaleway_audit_trail_trail.main", "organization_id"),
					resource.TestCheckResourceAttrSet("scaleway_audit_trail_trail.main", "region"),
					resource.TestCheckResourceAttrSet("scaleway_audit_trail_trail.main", "id"),
					resource.TestCheckNoResourceAttr("scaleway_audit_trail_trail.main", "cockpit"),
				),
			},
		},
	})
}

func TestAccTrailResource_Cockpit(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	projectID, projectIDExists := tt.Meta.ScwClient().GetDefaultProjectID()
	if !projectIDExists {
		t.Skip("No default project ID found, skipping test")
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"

						cockpit {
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
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
					}
				`, orgID),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckTrailResourceExists(tt, "scaleway_audit_trail_trail.main"),
					resource.TestCheckResourceAttr("scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckNoResourceAttr("scaleway_audit_trail_trail.main", "cockpit"),
				),
			},
		},
	})
}

func TestAccTrailResource_ImportByIdentity(t *testing.T) {
	if acctest.IsRunningOpenTofu() {
		t.Skip("Skipping TestAccTrailResource_ImportByIdentity because resource identity requires Terraform v1.12+")
	}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	orgID, orgIDExists := tt.Meta.ScwClient().GetDefaultOrganizationID()
	if !orgIDExists {
		t.Skip("No default organization ID found, skipping test")
	}

	region, regionExists := tt.Meta.ScwClient().GetDefaultRegion()
	if !regionExists {
		t.Skip("No default region found, skipping test")
	}

	resourceName := "scaleway_audit_trail_trail.main"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             checkTrailResourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
					}
				`, orgID),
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
			return err
		}

		expectedTargetProjectID := rs.Primary.Attributes["cockpit.target_project_id"]
		if trail.Cockpit == nil {
			if expectedTargetProjectID != "" {
				return fmt.Errorf("Audit Trail trail (%s) has no Cockpit destination but target_project_id is %s",
					rs.Primary.ID, expectedTargetProjectID)
			}

			return nil
		}

		if trail.Cockpit.TargetProjectID != expectedTargetProjectID {
			return fmt.Errorf("Audit Trail trail Cockpit target_project_id mismatch: expected %s, got %s",
				expectedTargetProjectID, trail.Cockpit.TargetProjectID)
		}

		return nil
	}
}

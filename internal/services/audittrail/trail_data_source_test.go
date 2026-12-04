package audittrail_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
)

func TestAccDataSourceTrail_Basic(t *testing.T) {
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
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					data "scaleway_audit_trail_trail" "main" {
						organization_id = "%s"
						region          = "%s"
					}
				`, orgID, region),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "organization_id", orgID),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "region", region.String()),
					resource.TestCheckResourceAttr("data.scaleway_audit_trail_trail.main", "id", fmt.Sprintf("%s/%s", region, orgID)),
				),
			},
		},
	})
}

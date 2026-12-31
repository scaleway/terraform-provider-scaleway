package domain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	domainSDK "github.com/scaleway/scaleway-sdk-go/api/domain/v2beta1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/logging"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/domain"
)

// testAccDomainZoneProjectID returns project_id for scaleway_domain_zone test configs: SDK default when set,
// otherwise the VCR placeholder so replay matches committed cassettes.
func testAccDomainZoneProjectID(tt *acctest.TestTools) string {
	pid, ok := tt.Meta.ScwClient().GetDefaultProjectID()
	if ok {
		if s := strings.TrimSpace(pid); s != "" {
			return s
		}
	}

	return testAccDomainZoneVCRProjectID
}

func TestAccDomainZone_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	testDNSZone := "tf-test-domain-zone-basic"
	logging.L.Debugf("TestAccScalewayDomainZone_Basic: test dns zone: %s, with domain: %s", testDNSZone, acctest.TestDomain)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckDomainZoneDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_domain_zone" "test" {
						domain     = "%s"
						subdomain  = "%s"
						project_id = "%s"
					}
				`, acctest.TestDomain, testDNSZone, testAccDomainZoneProjectID(tt)),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDomainZoneExists(tt, "scaleway_domain_zone.test"),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "subdomain", testDNSZone),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "domain", acctest.TestDomain),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "status", "active"),
					resource.TestCheckResourceAttrWith("scaleway_domain_zone.test", "srn", acctest.CheckSRN("dns", "zones")),
				),
			},
			{
				ResourceName:      "scaleway_domain_zone.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccDomainZone_RootZone(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	logging.L.Debugf("TestAccDomainZone_RootZone: test root zone with domain: %s", acctest.TestDomain)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckDomainZoneDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource "scaleway_domain_zone" "test" {
						domain     = "%s"
						subdomain  = ""
						project_id = "%s"
					}
				`, acctest.TestDomain, testAccDomainZoneProjectID(tt)),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDomainZoneExists(tt, "scaleway_domain_zone.test"),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "subdomain", ""),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "domain", acctest.TestDomain),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "status", "active"),
					resource.TestCheckResourceAttr("scaleway_domain_zone.test", "id", acctest.TestDomain),
				),
			},
		},
	})
}

// TestAccDomainZone_DeletedOutOfBand checks that a zone deleted outside Terraform is dropped
// from state on refresh instead of failing the read with "no zone found with the name ...".
func TestAccDomainZone_DeletedOutOfBand(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	testDNSZone := "tf-test-domain-zone-deleted-oob"

	config := fmt.Sprintf(`
		resource "scaleway_domain_zone" "test" {
			domain     = "%s"
			subdomain  = "%s"
			project_id = "%s"
		}
	`, acctest.TestDomain, testDNSZone, testAccDomainZoneProjectID(tt))

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckDomainZoneDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDomainZoneExists(tt, "scaleway_domain_zone.test"),
				),
			},
			{
				PreConfig: func() {
					domainAPI := domain.NewDomainAPI(tt.Meta)

					_, err := domainAPI.DeleteDNSZone(&domainSDK.DeleteDNSZoneRequest{
						ProjectID: testAccDomainZoneProjectID(tt),
						DNSZone:   domain.BuildZoneName(testDNSZone, acctest.TestDomain),
					})
					if err != nil {
						t.Fatalf("deleting dns zone out of band: %s", err)
					}
				},
				// Refresh only (no apply): the read must drop the deleted zone from
				// state without erroring, so the plan then wants to recreate it.
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func testAccCheckDomainZoneExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		domainAPI := domain.NewDomainAPI(tt.Meta)

		listDNSZones, err := domainAPI.ListDNSZones(&domainSDK.ListDNSZonesRequest{
			DNSZones: []string{domain.BuildZoneName(rs.Primary.Attributes["subdomain"], rs.Primary.Attributes["domain"])},
		})
		if err != nil {
			return err
		}

		if len(listDNSZones.DNSZones) == 0 {
			return fmt.Errorf("zone (%s) not found in: %s",
				rs.Primary.Attributes["subdomain"],
				rs.Primary.Attributes["domain"],
			)
		}

		return nil
	}
}

func testAccCheckDomainZoneDestroy(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_domain_zone" {
				continue
			}

			// check if the zone still exists
			domainAPI := domain.NewDomainAPI(tt.Meta)
			listDNSZones, err := domainAPI.ListDNSZones(&domainSDK.ListDNSZonesRequest{
				DNSZones: []string{domain.BuildZoneName(rs.Primary.Attributes["subdomain"], rs.Primary.Attributes["domain"])},
			})

			if httperrors.Is404(err) || httperrors.Is403(err) {
				return nil
			}

			if err != nil {
				return err
			}

			if listDNSZones.TotalCount > 0 {
				if rs.Primary.Attributes["subdomain"] == "" {
					return nil
				}

				return fmt.Errorf("zone %s still exist for domain: %s",
					rs.Primary.Attributes["subdomain"],
					rs.Primary.Attributes["domain"])
			}

			return nil
		}

		return nil
	}
}

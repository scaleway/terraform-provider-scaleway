package lb_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	lbSDK "github.com/scaleway/scaleway-sdk-go/api/lb/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/zonal"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/lb"
)

const frontendCertificateConfigBase = `
	resource scaleway_lb_ip ip01 {}

	resource scaleway_lb lb01 {
		ip_id = scaleway_lb_ip.ip01.id
		name  = "test-lb-frontend-certificate"
		type  = "lb-s"
	}

	resource scaleway_lb_backend bkd01 {
		lb_id            = scaleway_lb.lb01.id
		forward_protocol = "http"
		forward_port     = 443
		proxy_protocol   = "none"
	}

	resource scaleway_lb_certificate cert01 {
		lb_id = scaleway_lb.lb01.id
		name  = "test-frontend-certificate-01"
		letsencrypt {
			common_name = "${replace(scaleway_lb_ip.ip01.ip_address, ".", "-")}.lb.${scaleway_lb.lb01.region}.scw.cloud"
		}
	}

	resource scaleway_lb_certificate cert02 {
		lb_id = scaleway_lb.lb01.id
		name  = "test-frontend-certificate-02"
		letsencrypt {
			common_name = "sub1.${replace(scaleway_lb_ip.ip01.ip_address, ".", "-")}.lb.${scaleway_lb.lb01.region}.scw.cloud"
		}
	}
`

func TestAccFrontendCertificate_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			isFrontendCertificateDestroyed(tt),
			isFrontendDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: frontendCertificateConfigBase + `
					resource scaleway_lb_frontend frt01 {
						lb_id                 = scaleway_lb.lb01.id
						backend_id            = scaleway_lb_backend.bkd01.id
						name                  = "frt01"
						inbound_port          = 443
						external_certificates = true
					}

					resource scaleway_lb_frontend_certificate fc01 {
						frontend_id    = scaleway_lb_frontend.frt01.id
						certificate_id = scaleway_lb_certificate.cert01.id
					}

					resource scaleway_lb_frontend_certificate fc02 {
						frontend_id    = scaleway_lb_frontend.frt01.id
						certificate_id = scaleway_lb_certificate.cert02.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isFrontendCertificatePresent(tt, "scaleway_lb_frontend.frt01", "scaleway_lb_certificate.cert01"),
					isFrontendCertificatePresent(tt, "scaleway_lb_frontend.frt01", "scaleway_lb_certificate.cert02"),
					resource.TestCheckResourceAttrPair("scaleway_lb_frontend_certificate.fc01", "frontend_id", "scaleway_lb_frontend.frt01", "id"),
					resource.TestCheckResourceAttrPair("scaleway_lb_frontend_certificate.fc01", "certificate_id", "scaleway_lb_certificate.cert01", "id"),
					resource.TestCheckResourceAttrSet("scaleway_lb_frontend_certificate.fc01", "zone"),
					resource.TestCheckNoResourceAttr("scaleway_lb_frontend.frt01", "certificate_ids.#"),
				),
			},
			{
				Config: frontendCertificateConfigBase + `
					resource scaleway_lb_frontend frt01 {
						lb_id                 = scaleway_lb.lb01.id
						backend_id            = scaleway_lb_backend.bkd01.id
						name                  = "frt01-renamed"
						inbound_port          = 443
						external_certificates = true
					}

					resource scaleway_lb_frontend_certificate fc01 {
						frontend_id    = scaleway_lb_frontend.frt01.id
						certificate_id = scaleway_lb_certificate.cert01.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("scaleway_lb_frontend.frt01", "name", "frt01-renamed"),
					isFrontendCertificatePresent(tt, "scaleway_lb_frontend.frt01", "scaleway_lb_certificate.cert01"),
					isFrontendCertificateAbsent(tt, "scaleway_lb_frontend.frt01", "scaleway_lb_certificate.cert02"),
				),
			},
			{
				ResourceName:            "scaleway_lb_frontend_certificate.fc01",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
		},
	})
}

func isFrontendCertificateAbsent(tt *acctest.TestTools, f, c string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[f]
		if !ok {
			return fmt.Errorf("resource not found: %s", f)
		}

		cs, ok := s.RootModule().Resources[c]
		if !ok {
			return fmt.Errorf("resource not found: %s", c)
		}

		lbAPI, zone, ID, err := lb.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		frEnd, err := lbAPI.GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
			FrontendID: ID,
			Zone:       zone,
		})
		if err != nil {
			return err
		}

		if slices.Contains(frEnd.CertificateIDs, locality.ExpandID(cs.Primary.ID)) {
			return fmt.Errorf("certificate %s is still bound to frontend %s", c, f)
		}

		return nil
	}
}

func isFrontendCertificateDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, rs := range state.RootModule().Resources {
			if rs.Type != "scaleway_lb_frontend_certificate" {
				continue
			}

			zone, certificateID, frontendID, err := zonal.ParseNestedID(rs.Primary.ID)
			if err != nil {
				return err
			}

			frEnd, err := lbSDK.NewZonedAPI(tt.Meta.ScwClient()).GetFrontend(&lbSDK.ZonedAPIGetFrontendRequest{
				FrontendID: frontendID,
				Zone:       zone,
			})
			if httperrors.Is404(err) {
				continue
			}

			if err != nil {
				return err
			}

			if slices.Contains(frEnd.CertificateIDs, certificateID) {
				return fmt.Errorf("certificate %s is still bound to frontend %s", certificateID, frontendID)
			}
		}

		return nil
	}
}

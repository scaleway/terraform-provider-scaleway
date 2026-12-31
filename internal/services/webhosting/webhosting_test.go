package webhosting_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	webhostingSDK "github.com/scaleway/scaleway-sdk-go/api/webhosting/v1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/webhosting"
)

var DestroyWaitTimeout = 3 * time.Minute

func TestAccWebhosting_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		initialEmail = "hashicorp@scaleway.com"
		updatedEmail = "updated@example.com"
		config       = `
				data "scaleway_webhosting_offer" "by_name" {
				  name = "essential"
				  control_panel = "Cpanel"
				}

				resource "scaleway_webhosting" "main" {
				  offer_id     = data.scaleway_webhosting_offer.by_name.offer_id
				  email        = %q
				  domain       = "devtools-tf-tests.scaleway.com"
				  tags         = ["devtools", "provider", "terraform"]
				}
				`
	)

	var hostingID string

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckWebhostingDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(config, initialEmail),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckWebhostingExists(tt, "scaleway_webhosting.main"),
					resource.TestCheckResourceAttrPair("scaleway_webhosting.main", "offer_id", "data.scaleway_webhosting_offer.by_name", "offer_id"),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "email", initialEmail),
					acctest.CheckResourceIDPersisted("scaleway_webhosting.main", &hostingID),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "domain", "devtools-tf-tests.scaleway.com"),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "status", webhostingSDK.HostingStatusReady.String()),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.0", "devtools"),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.1", "provider"),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.2", "terraform"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "created_at"),
					acctest.CheckResourceAttrUUID("scaleway_webhosting.main", "id"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.name"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.type"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.ttl"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.value"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.priority"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "records.0.status"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "name_servers.0.hostname"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "name_servers.0.status"),
					resource.TestCheckResourceAttrSet("scaleway_webhosting.main", "name_servers.0.is_default"),
				),
			},
			{
				Config: fmt.Sprintf(config, updatedEmail),
				Check: resource.ComposeTestCheckFunc(
					acctest.CheckResourceIDPersisted("scaleway_webhosting.main", &hostingID),
					resource.TestCheckResourceAttr("scaleway_webhosting.main", "email", updatedEmail),
				),
			},
			{
				ResourceName:      "scaleway_webhosting.main",
				ImportState:       true,
				ImportStateVerify: true,
				// The API can append its managed "internal" tag between reads.
				ImportStateVerifyIgnore: []string{
					"tags.#", "tags.3",
					"updated_at",
				},
			},
			{
				PreConfig: func() {
					api, region, id, err := webhosting.NewAPIWithRegionAndID(tt.Meta, hostingID)
					if err != nil {
						t.Fatal(err)
					}

					_, err = api.UpdateHosting(&webhostingSDK.HostingAPIUpdateHostingRequest{
						Region:    region,
						HostingID: id,
						Email:     new("outside@example.com"),
					}, scw.WithContext(t.Context()))
					if err != nil {
						t.Fatal(err)
					}
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check:              resource.TestCheckResourceAttr("scaleway_webhosting.main", "email", "outside@example.com"),
			},
		},
	})
}

func testAccCheckWebhostingExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		api, region, id, err := webhosting.NewAPIWithRegionAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = api.GetHosting(&webhostingSDK.HostingAPIGetHostingRequest{
			HostingID: id,
			Region:    region,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func testAccCheckWebhostingDestroy(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_webhosting" {
					continue
				}

				api, region, id, err := webhosting.NewAPIWithRegionAndID(tt.Meta, rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				res, err := api.GetHosting(&webhostingSDK.HostingAPIGetHostingRequest{
					HostingID: id,
					Region:    region,
				})

				switch {
				case err == nil:
					if res != nil && res.Status != webhostingSDK.HostingStatusUnknownStatus {
						return retry.RetryableError(fmt.Errorf("hosting (%s) still exists", rs.Primary.ID))
					}

					continue
				case httperrors.Is404(err):
					continue
				default:
					return retry.NonRetryableError(err)
				}
			}

			return nil
		})
	}
}

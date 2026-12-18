package webhosting_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	webhostingSDK "github.com/scaleway/scaleway-sdk-go/api/webhosting/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/env"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/webhosting"
)

var DestroyWaitTimeout = 3 * time.Minute

// TestAccWebhosting_Basic is the cassette-backed test: a fixed domain and tags,
// replayed in normal CI. It is skipped while recording (the nightly) because the
// hosting is created with a monthly commitment and cannot be deleted immediately,
// so its fixed domain stays reserved region-wide (409 on recreate) and the
// internal test org asynchronously adds an "internal" tag that breaks the declared
// tag list. Set TF_ACC_WEBHOSTING=true to regenerate this cassette live.
func TestAccWebhosting_Basic(t *testing.T) {
	if isRecording() && !recordingWebhostingBasic() {
		t.Skip("skipped while recording; set TF_ACC_WEBHOSTING=true to regenerate this cassette")
	}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const domain = "devtools-tf-tests-v3.scaleway.com"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckWebhostingDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: testAccWebhostingConfig(domain, true),
				Check:  testAccWebhostingChecks(tt, domain, true),
			},
		},
	})
}

// TestAccWebhosting_Nightly is a live-only drift check for the nightly. It creates
// a real hosting with a throwaway random domain (avoids the commitment 409) and no
// tags (the internal test org adds an async "internal" tag). It is not
// cassette-backed, so it runs only while recording and is skipped on replay (and
// when regenerating the Basic cassette).
func TestAccWebhosting_Nightly(t *testing.T) {
	if !isRecording() || recordingWebhostingBasic() {
		t.Skip("nightly live test: runs only while recording cassettes")
	}

	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	domain := sdkacctest.RandomWithPrefix("devtools-tf-tests") + ".com"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             testAccCheckWebhostingDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: testAccWebhostingConfig(domain, false),
				Check:  testAccWebhostingChecks(tt, domain, false),
			},
		},
	})
}

// isRecording reports whether cassettes are being recorded against the live API.
func isRecording() bool {
	return os.Getenv(env.UpdateCassettes) == "true"
}

// recordingWebhostingBasic reports the explicit opt-in to regenerate the Basic
// cassette (fixed domain + tags) instead of running the throwaway nightly test.
func recordingWebhostingBasic() bool {
	return os.Getenv(env.AccWebhosting) == "true"
}

func testAccWebhostingConfig(domain string, withTags bool) string {
	tagsHCL := ""
	if withTags {
		tagsHCL = `tags = ["devtools", "provider", "terraform"]`
	}

	return fmt.Sprintf(`
	data "scaleway_webhosting_offer" "by_name" {
	  name = "essential"
	  control_panel = "Cpanel"
	}

	resource "scaleway_webhosting" "main" {
	  offer_id     = data.scaleway_webhosting_offer.by_name.offer_id
	  email        = "hashicorp@scaleway.com"
	  domain       = %[1]q
	  %[2]s
	}
	`, domain, tagsHCL)
}

func testAccWebhostingChecks(tt *acctest.TestTools, domain string, withTags bool) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{
		testAccCheckWebhostingExists(tt, "scaleway_webhosting.main"),
		resource.TestCheckResourceAttrPair("scaleway_webhosting.main", "offer_id", "data.scaleway_webhosting_offer.by_name", "offer_id"),
		resource.TestCheckResourceAttr("scaleway_webhosting.main", "email", "hashicorp@scaleway.com"),
		resource.TestCheckResourceAttr("scaleway_webhosting.main", "domain", domain),
		resource.TestCheckResourceAttr("scaleway_webhosting.main", "status", webhostingSDK.HostingStatusReady.String()),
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
	}

	if withTags {
		checks = append(checks,
			resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.0", "devtools"),
			resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.1", "provider"),
			resource.TestCheckResourceAttr("scaleway_webhosting.main", "tags.2", "terraform"),
		)
	}

	return resource.ComposeTestCheckFunc(checks...)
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
					// A hosting engaged in a commitment cannot be deleted before
					// the commitment ends; the resource only schedules its
					// deletion. Treat a still-committed hosting as destroyed.
					if res != nil && res.Commitment != nil {
						continue
					}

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

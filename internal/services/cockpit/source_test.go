package cockpit_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	cockpitSDK "github.com/scaleway/scaleway-sdk-go/api/cockpit/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/cockpit"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
)

var DestroyWaitTimeout = 3 * time.Minute

func TestAccCockpitSource_Basic_metrics(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             isSourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_datasource_basic"
				  	}

					resource "scaleway_cockpit_source" "main" {
						timeouts {
							default = "20m"
							create  = "10m"
						}
					  project_id = scaleway_account_project.project.id
					  name       = "my-source"
					  type       = "metrics"
					  retention_days      = 31
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttrWith("scaleway_cockpit_source.main", "srn", acctest.CheckSRN("cockpit", "data-sources")),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "timeouts.default", "20m"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "name", "my-source"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "type", "metrics"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "region", "fr-par"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "retention_days", "31"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "push_url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "origin"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "synchronized_with_grafana"),
					resource.TestCheckResourceAttrPair("scaleway_cockpit_source.main", "project_id", "scaleway_account_project.project", "id"),
				),
			},
		},
	})
}

func TestAccCockpitSource_Basic_logs(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             isSourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_datasource_basic"
				  	}

					resource "scaleway_cockpit_source" "main" {
					  project_id = scaleway_account_project.project.id
					  name       = "my-source"
					  type       = "logs"
					  retention_days  = 31

					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "name", "my-source"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "type", "logs"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "region", "fr-par"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "push_url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "origin"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "synchronized_with_grafana"),
					resource.TestCheckResourceAttrPair("scaleway_cockpit_source.main", "project_id", "scaleway_account_project.project", "id"),
				),
			},
		},
	})
}

func TestAccCockpitSource_retention_days(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             isSourceDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_datasource_basic"
				  	}

					resource "scaleway_cockpit_source" "main" {
					  project_id = scaleway_account_project.project.id
					  name       = "my-source"
					  type       = "logs"
					  retention_days       = 13

					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "name", "my-source"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "type", "logs"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "region", "fr-par"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "retention_days", "13"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "push_url"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "origin"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "created_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_cockpit_source.main", "synchronized_with_grafana"),
					resource.TestCheckResourceAttrPair("scaleway_cockpit_source.main", "project_id", "scaleway_account_project.project", "id"),
				),
			},
		},
	})
}

func TestCockpitSourceRetentionDaysBounds(t *testing.T) {
	var schemaResp fwresource.SchemaResponse

	cockpit.NewSourceResource().Schema(t.Context(), fwresource.SchemaRequest{}, &schemaResp)

	retentionDays, ok := schemaResp.Schema.Attributes["retention_days"].(schema.Int64Attribute)
	if !ok {
		t.Fatal("retention_days is not an Int64Attribute")
	}

	for days, wantErr := range map[int64]bool{0: true, 1: false, 1825: false, 1826: true} {
		resp := validator.Int64Response{}

		for _, v := range retentionDays.Validators {
			v.ValidateInt64(t.Context(), validator.Int64Request{ConfigValue: types.Int64Value(days)}, &resp)
		}

		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("retention_days = %d: got %v, want error %t", days, resp.Diagnostics, wantErr)
		}
	}
}

func TestAccCockpitSource_Update(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             isSourceDestroyed(tt),
		Steps: []resource.TestStep{
			// Initial creation
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_source_update"
					}

					resource "scaleway_cockpit_source" "main" {
						project_id = scaleway_account_project.project.id
						name       = "initial-name"
						type       = "logs"
						retention_days = 10
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "name", "initial-name"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "retention_days", "10"),
				),
			},
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_source_update"
					}

					resource "scaleway_cockpit_source" "main" {
						project_id = scaleway_account_project.project.id
						name       = "initial-name"
						type       = "logs"
						retention_days = 20
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "retention_days", "20"),
				),
			},
			{
				Config: `
					resource "scaleway_account_project" "project" {
						name = "tf_tests_cockpit_source_update"
					}

					resource "scaleway_cockpit_source" "main" {
						project_id = scaleway_account_project.project.id
						name       = "updated-name"
						type       = "logs"
						retention_days = 20
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isSourcePresent(tt, "scaleway_cockpit_source.main"),
					resource.TestCheckResourceAttr("scaleway_cockpit_source.main", "name", "updated-name"),
				),
			},
		},
	})
}

func isSourcePresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource cockpit source not found: %s", n)
		}

		api, region, ID, err := cockpit.NewAPIWithRegionAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		err = transport.RetryOnStatus(tt.T.Context(), transport.IAMPropagation, func(ctx context.Context) error {
			_, err := api.GetDataSource(&cockpitSDK.RegionalAPIGetDataSourceRequest{
				Region:       region,
				DataSourceID: ID,
			})

			return err
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func isSourceDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()

		return retry.RetryContext(ctx, DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_cockpit_source" {
					continue
				}

				api, region, id, err := cockpit.NewAPIWithRegionAndID(tt.Meta, rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				_, err = api.GetDataSource(&cockpitSDK.RegionalAPIGetDataSourceRequest{
					Region:       region,
					DataSourceID: id,
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("cockpit source (%s) still exists", rs.Primary.ID))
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

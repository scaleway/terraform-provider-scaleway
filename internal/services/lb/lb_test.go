package lb_test

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	lbSDK "github.com/scaleway/scaleway-sdk-go/api/lb/v1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	ipamchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/ipam/testfuncs"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/lb"
	lbtestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/lb/testfuncs"
	vpcchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/vpc/testfuncs"
)

func TestAccLB_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-basic"
						description = "a description"
						type = "LB-S"
						tags = ["basic"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_lb.main", "srn", acctest.CheckSRN("lb", "lbs")),
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrUUID("scaleway_lb.main", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-basic"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-S"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "1"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "description", "a description"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ssl_compatibility_level", lbSDK.SSLCompatibilityLevelSslCompatibilityLevelIntermediate.String()),
				),
			},
			{
				Config: `
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-rename"
						description = "another description"
						type = "LB-S"
						tags = ["basic", "tag2"]
						ssl_compatibility_level = "ssl_compatibility_level_modern"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrUUID("scaleway_lb.main", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-rename"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "2"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "description", "another description"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ssl_compatibility_level", lbSDK.SSLCompatibilityLevelSslCompatibilityLevelModern.String()),
				),
			},
			{
				ResourceName:            "scaleway_lb.main",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"external_private_networks"},
			},
		},
	})
}

func TestAccLB_Private(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource scaleway_lb main {
						name = "test-lb-basic"
						description = "a description"
						type = "LB-S"
						tags = ["basic"]
						assign_flexible_ip = false
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrUUID("scaleway_lb.main", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "assign_flexible_ip", "false"),
					resource.TestCheckNoResourceAttr("scaleway_lb.main", "ip_address"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-basic"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-S"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "1"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "description", "a description"),
				),
			},
			{
				Config: `
					resource scaleway_lb main {
						name = "test-lb-rename"
						description = "another description"
						type = "LB-S"
						tags = ["basic", "tag2"]
						assign_flexible_ip = false
						ssl_compatibility_level = "ssl_compatibility_level_modern"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrUUID("scaleway_lb.main", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "assign_flexible_ip", "false"),
					resource.TestCheckNoResourceAttr("scaleway_lb.main", "ip_address"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-rename"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "2"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "description", "another description"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ssl_compatibility_level", lbSDK.SSLCompatibilityLevelSslCompatibilityLevelModern.String()),
				),
			},
		},
	})
}

func TestAccLB_AssignedIPs(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource scaleway_lb main {
						name = "test-lb-assigned-ips"
						description = "a description"
						type = "LB-S"
						tags = ["basic"]
						assign_flexible_ip = true
					    assign_flexible_ipv6 = true
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "assign_flexible_ip", "true"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "assign_flexible_ipv6", "true"),
					acctest.CheckResourceAttrIPv4("scaleway_lb.main", "ip_address"),
					acctest.CheckResourceAttrIPv6("scaleway_lb.main", "ipv6_address"),
				),
			},
		},
	})
}

func TestAccLB_WithIPv6(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_lb_ip" "v4" {
					}
				`,
			},
			{
				Config: `
					resource "scaleway_lb_ip" "v4" {
					}
					
					resource "scaleway_lb_ip" "v6" {
					  is_ipv6 = true
					}

					resource scaleway_lb main {
					    ip_ids = [scaleway_lb_ip.v4.id, scaleway_lb_ip.v6.id]
						name   = "test-lb-ip-ids"
						type   = "LB-S"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrIPv4("scaleway_lb.main", "ip_address"),
					acctest.CheckResourceAttrIPv6("scaleway_lb.main", "ipv6_address"),
				),
			},
		},
	})
}

func TestAccLB_UpdateToIPv6(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_lb_ip" "v4" {
					}
					resource scaleway_lb main {
					    ip_ids = [scaleway_lb_ip.v4.id]
						name   = "test-lb-ip-ids"
						type   = "LB-S"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrIPv4("scaleway_lb.main", "ip_address"),
				),
			},
			{
				Config: `
					resource "scaleway_lb_ip" "v4" {
					}
					resource "scaleway_lb_ip" "v6" {
					  is_ipv6 = true
					}
					resource scaleway_lb main {
					    ip_ids = [scaleway_lb_ip.v4.id, scaleway_lb_ip.v6.id]
						name   = "test-lb-ip-ids"
						type   = "LB-S"
					}
				`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("scaleway_lb.main", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrIPv4("scaleway_lb.main", "ip_address"),
					acctest.CheckResourceAttrIPv6("scaleway_lb.main", "ipv6_address"),
				),
			},
		},
	})
}

func TestAccLB_WithIpamIP(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			lbtestfuncs.IsLbDestroyed(tt),
			ipamchecks.CheckIPDestroy(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_ipam_ip" "ip01" {
					  source {
					    regional = true
					  }
					}

					resource scaleway_lb main {
					  name        = "test-lb-ipam-ip"
					  type        = "LB-S"
					  ipam_ip_ids = [scaleway_ipam_ip.ip01.id]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ipam_ip_ids.#", "1"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ipam_ip_ids.0", "scaleway_ipam_ip.ip01", "id"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ip_address", "scaleway_ipam_ip.ip01", "address"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ip_ids.#", "0"),
				),
			},
			{
				Config: `
					resource "scaleway_ipam_ip" "ip01" {
					  source {
					    regional = true
					  }
					}

					resource "scaleway_ipam_ip" "ip02" {
					  is_ipv6 = true
					  source {
					    regional = true
					  }
					}

					resource scaleway_lb main {
					  name        = "test-lb-ipam-ip"
					  type        = "LB-S"
					  ipam_ip_ids = [scaleway_ipam_ip.ip01.id, scaleway_ipam_ip.ip02.id]
					}
				`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("scaleway_lb.main", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ipam_ip_ids.#", "2"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ip_address", "scaleway_ipam_ip.ip01", "address"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ipv6_address", "scaleway_ipam_ip.ip02", "address"),
				),
			},
			{
				Config: `
					resource "scaleway_ipam_ip" "ip01" {
					  source {
					    regional = true
					  }
					}

					resource "scaleway_ipam_ip" "ip02" {
					  is_ipv6 = true
					  source {
					    regional = true
					  }
					}

					resource scaleway_lb main {
					  name        = "test-lb-ipam-ip"
					  type        = "LB-S"
					  ipam_ip_ids = [scaleway_ipam_ip.ip01.id]
					}
				`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("scaleway_lb.main", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "ipam_ip_ids.#", "1"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ipam_ip_ids.0", "scaleway_ipam_ip.ip01", "id"),
				),
			},
		},
	})
}

func TestAccLB_IpamIPMultiAZ(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			lbtestfuncs.IsLbDestroyed(tt),
			ipamchecks.CheckIPDestroy(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_ipam_ip" "shared" {
					  source {
					    regional = true
					  }
					}

					resource scaleway_lb main {
					  name        = "test-lb-ipam-multi-az-main"
					  type        = "LB-S"
					  zone        = "fr-par-1"
					  ipam_ip_ids = [scaleway_ipam_ip.shared.id]
					}

					resource scaleway_lb backup {
					  name        = "test-lb-ipam-multi-az-backup"
					  type        = "LB-S"
					  zone        = "fr-par-2"
					  ipam_ip_ids = [scaleway_ipam_ip.shared.id]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					isLbPresent(tt, "scaleway_lb.backup"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ipam_ip_ids.0", "scaleway_ipam_ip.shared", "id"),
					resource.TestCheckResourceAttrPair("scaleway_lb.backup", "ipam_ip_ids.0", "scaleway_ipam_ip.shared", "id"),
					resource.TestCheckResourceAttrPair("scaleway_lb.main", "ip_address", "scaleway_ipam_ip.shared", "address"),
					resource.TestCheckResourceAttrPair("scaleway_lb.backup", "ip_address", "scaleway_ipam_ip.shared", "address"),
				),
			},
		},
	})
}

func TestAccLB_Migrate(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	lbID := ""

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					### IP for LB IP
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-migration"
						type = "LB-S"
						tags = ["basic", "tag2"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["scaleway_lb.main"]
						if !ok {
							return fmt.Errorf("resource not found: %s", "scaleway_lb.main")
						}

						lbID = rs.Primary.ID

						return nil
					},
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-S"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-migration"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "2"),
				),
			},
			{
				Config: `
					### IP for LB IP
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-migrate-lb-gp-m"
						type = "LB-GP-M"
						tags = ["migration"]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["scaleway_lb.main"]
						if !ok {
							return fmt.Errorf("resource not found: %s", "scaleway_lb.main")
						}

						if rs.Primary.ID != lbID {
							return errors.New("LB id has changed")
						}

						return nil
					},
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-GP-M"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-migrate-lb-gp-m"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "1"),
				),
			},
			{
				Config: `
					### IP for LB IP
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-migrate-lb-gp-m"
						type = "LB-GP-M"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-GP-M"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-migrate-lb-gp-m"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "0"),
				),
			},
			{
				Config: `
					### IP for LB IP
					resource scaleway_lb_ip main {
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-migrate-down"
						type = "LB-S"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-S"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-migrate-down"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "tags.#", "0"),
				),
			},
		},
	})
}

func TestAccLB_WithPrivateNetworksIPAMIDs(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(
			lbtestfuncs.IsLbDestroyed(tt),
			vpcchecks.CheckPrivateNetworkDestroy(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: `
				resource "scaleway_vpc" "vpc01" {
				  name = "my vpc"
				}
				
				resource "scaleway_vpc_private_network" "pn01" {
				  vpc_id = scaleway_vpc.vpc01.id
				  ipv4_subnet {
					subnet = "172.16.32.0/22"
				  }
				}
				
				resource "scaleway_ipam_ip" "ip01" {
				  address = "172.16.32.7"
				  source {
					private_network_id = scaleway_vpc_private_network.pn01.id
				  }
				}
				
				resource scaleway_lb lb01 {
				  name = "test-lb-with-private-network-ipam"
				  type = "LB-S"
				
				  private_network {
				    private_network_id = scaleway_vpc_private_network.pn01.id
				    ipam_ids = [scaleway_ipam_ip.ip01.id]
				  }	
				}

				data "scaleway_ipam_ip" "by_name" {
				  resource {
					name = scaleway_lb.lb01.name
					type = "lb_server"
				  }
				  type = "ipv4"
				}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.lb01"),
					resource.TestCheckResourceAttrPair(
						"scaleway_lb.lb01", "private_network.0.private_network_id",
						"scaleway_vpc_private_network.pn01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_lb.lb01", "private_network.0.ipam_ids.0",
						"scaleway_ipam_ip.ip01", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_ipam_ip.ip01", "address_cidr",
						"data.scaleway_ipam_ip.by_name", "address_cidr"),
					resource.TestCheckResourceAttrSet("scaleway_lb.lb01", "private_ips.0.id"),
					resource.TestCheckResourceAttrSet("scaleway_lb.lb01", "private_ips.0.address"),
				),
			},
		},
	})
}

func TestAccLB_WithoutPNConfig(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource "scaleway_lb_ip" "ip01" {}

					resource "scaleway_vpc_private_network" "pn" {
						name = "pn-with-lb-static"
					}

					resource "scaleway_lb" "lb01" {
					    ip_id = scaleway_lb_ip.ip01.id
						name = "test-lb-with-pn-static-cidr"
						type = "LB-S"
						private_network {
							private_network_id = scaleway_vpc_private_network.pn.id
						}
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.lb01"),
					isIPPresent(tt, "scaleway_lb_ip.ip01"),
					resource.TestCheckResourceAttrPair(
						"scaleway_lb.lb01", "private_network.0.private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.lb01",
						"private_network.0.status", lbSDK.PrivateNetworkStatusReady.String()),
					resource.TestCheckResourceAttr("scaleway_lb.lb01",
						"private_network.0.dhcp_config", "true"),
				),
			},
		},
	})
}

func TestAccLB_DifferentLocalityIPID(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             lbtestfuncs.IsLbDestroyed(tt),
		Steps: []resource.TestStep{
			{
				Config: `
					resource scaleway_lb_ip main {
						zone = "fr-par-2"
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-basic"
						type = "LB-S"
						zone = "fr-par-1"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isLbPresent(tt, "scaleway_lb.main"),
					acctest.CheckResourceAttrUUID("scaleway_lb.main", "id"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "name", "test-lb-basic"),
					resource.TestCheckResourceAttr("scaleway_lb.main", "type", "LB-S"),
				),
				ExpectError: regexp.MustCompile("has different locality than the resource"),
			},
			{
				Config: `
					resource scaleway_lb_ip main {
						zone = "fr-par-2"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isIPPresent(tt, "scaleway_lb_ip.main"),
				),
			},
			{
				Config: `
					resource scaleway_lb_ip main {
						zone = "fr-par-2"
					}

					resource scaleway_lb main {
						ip_id = scaleway_lb_ip.main.id
						name = "test-lb-basic"
						type = "LB-S"
						zone = "fr-par-1"
					}
				`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("has different locality than the resource"),
			},
		},
	})
}

func isLbPresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		lbAPI, zone, ID, err := lb.NewAPIWithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = lbAPI.GetLB(&lbSDK.ZonedAPIGetLBRequest{
			LBID: ID,
			Zone: zone,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func TestLbUpgradeV1SchemaUpgradeFunc(t *testing.T) {
	v0Schema := map[string]any{
		"id": "fr-par/22c61530-834c-4ab4-aa71-aaaa2ac9d45a",
	}
	v1Schema := map[string]any{
		"id": "fr-par-1/22c61530-834c-4ab4-aa71-aaaa2ac9d45a",
	}

	actual, err := lb.UpgradeStateV1Func(t.Context(), v0Schema, nil)
	if err != nil {
		t.Fatalf("error migrating state: %s", err)
	}

	if !reflect.DeepEqual(v1Schema, actual) {
		t.Fatalf("\n\nexpected:\n\n%#v\n\ngot:\n\n%#v\n\n", v1Schema, actual)
	}
}

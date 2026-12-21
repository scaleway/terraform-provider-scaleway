package instance_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	instanceSDK "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance"
	instancechecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/testfuncs"
	vpcchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/vpc/testfuncs"
)

func TestAccPrivateNetworkInterface_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			isPrivateNetworkInterfaceDestroyed(tt),
			vpcchecks.CheckVPCDestroy(tt),
			instancechecks.IsServerDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
					resource scaleway_vpc main {
						name = "TestAccPrivateNetworkInterface_Basic"
					}

					resource scaleway_vpc_private_network pn {
						name = "TestAccPrivateNetworkInterface_Basic"
						vpc_id = scaleway_vpc.main.id
					}

					resource "scaleway_instance_server" "server" {
						image = "%s"
						type  = "DEV1-S"
						state = "stopped"
					}

					resource scaleway_instance_private_network_interface pni {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
					}
				`, ubuntuJammyImageLabel),
				Check: resource.ComposeTestCheckFunc(
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "mac_address"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "private_network_id"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "server_id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id", "scaleway_instance_server.server", "project_id"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "tags.#", "0"),
				),
			},
			{
				Config: fmt.Sprintf(`
					resource scaleway_vpc main {
						name = "TestAccPrivateNetworkInterface_Basic"
					}

					resource scaleway_vpc_private_network pn {
						name = "TestAccPrivateNetworkInterface_Basic"
						vpc_id = scaleway_vpc.main.id
					}

					resource "scaleway_instance_server" "server" {
						image = "%s"
						type  = "DEV1-S"
						state = "stopped"
					}

					resource scaleway_instance_private_network_interface pni {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
						tags = ["tag1", "tag2"]
					}
				`, ubuntuJammyImageLabel),
				Check: resource.ComposeTestCheckFunc(
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "mac_address"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "private_network_id"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "server_id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id", "scaleway_instance_server.server", "project_id"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "tags.#", "2"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "tags.0", "tag1"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "tags.1", "tag2"),
				),
			},
			{
				ResourceName:      "scaleway_instance_private_network_interface.pni",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: fmt.Sprintf(`
					resource scaleway_vpc main {
						name = "TestAccPrivateNetworkInterface_Basic"
					}

					resource scaleway_vpc_private_network pn {
						name = "TestAccPrivateNetworkInterface_Basic"
						vpc_id = scaleway_vpc.main.id
					}

					resource "scaleway_instance_server" "server" {
						image = "%s"
						type  = "DEV1-S"
						state = "stopped"
					}

					resource scaleway_instance_private_network_interface pni {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
					}
				`, ubuntuJammyImageLabel),
				Check: resource.ComposeTestCheckFunc(
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "mac_address"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "private_network_id"),
					resource.TestCheckResourceAttrSet("scaleway_instance_private_network_interface.pni", "server_id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id", "scaleway_instance_server.server", "project_id"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "tags.#", "0"),
				),
			},
		},
	})
}

func TestAccPrivateNetworkInterface_WithIPAM(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	pniID := ""
	unchangedConfig := fmt.Sprintf(`
		resource "scaleway_vpc" "vpc" {
			name = "TestAccScalewayInstancePrivateNetworkInterface_IPAM"
		}

		resource "scaleway_vpc_private_network" "pn" {
			name = "TestAccScalewayInstancePrivateNetworkInterface_IPAM"
			ipv4_subnet {
				subnet = "172.16.64.0/22"
			}
			vpc_id = scaleway_vpc.vpc.id
		}

		resource "scaleway_instance_server" "server" {
			name  = "TestAccScalewayInstancePrivateNetworkInterface_IPAM"
			image = "%s"
			type  = "PLAY2-MICRO"
		}
`, ubuntuJammyImageLabel)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			isPrivateNetworkInterfaceDestroyed(tt),
			vpcchecks.CheckVPCDestroy(tt),
			instancechecks.IsServerDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: unchangedConfig + `
					resource "scaleway_ipam_ip" "ip1" {
						address = "172.16.64.7"
						source {
							private_network_id = scaleway_vpc_private_network.pn.id
						}
						tags = [ "ip1" ]
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						private_network_id = scaleway_vpc_private_network.pn.id
						server_id          = scaleway_instance_server.server.id
						ip_ids             = [scaleway_ipam_ip.ip1.id]
					}

					data "scaleway_ipam_ip" "by_id" {
						resource {
							id   = scaleway_instance_private_network_interface.pni.id
							type = "instance_private_nic"
						}
						type = "ipv4"
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair(
						"scaleway_instance_private_network_interface.pni", "private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_instance_private_network_interface.pni", "ip_ids.0",
						"scaleway_ipam_ip.ip1", "id"),
					resource.TestCheckResourceAttrPair(
						"scaleway_ipam_ip.ip1", "address_cidr",
						"data.scaleway_ipam_ip.by_id", "address_cidr"),
					resource.TestCheckResourceAttrPair(
						"scaleway_instance_private_network_interface.pni", "project_id",
						"scaleway_instance_server.server", "project_id"),
					acctest.CheckResourceIDPersisted("scaleway_instance_private_network_interface.pni", &pniID),
				),
			},
			{
				Config: unchangedConfig + `
					resource "scaleway_ipam_ip" "ip1" {
						address = "172.16.64.7"
						source {
							private_network_id = scaleway_vpc_private_network.pn.id
						}
						tags = [ "ip1" ]
					}
					resource "scaleway_ipam_ip" "ip2" {
						address = "172.16.64.139"
						source {
							private_network_id = scaleway_vpc_private_network.pn.id
						}
						tags = [ "ip2" ]
					}
					resource "scaleway_ipam_ip" "ip3" {
						address = "172.16.64.25"
						source {
							private_network_id = scaleway_vpc_private_network.pn.id
						}
						tags = [ "ip3" ]
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						private_network_id = scaleway_vpc_private_network.pn.id
						server_id          = scaleway_instance_server.server.id
						ip_ids = [
							scaleway_ipam_ip.ip1.id,
							scaleway_ipam_ip.ip2.id,
							scaleway_ipam_ip.ip3.id,
						]
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair(
						"scaleway_instance_private_network_interface.pni", "private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					acctest.CheckResourceAttrPairInSet(
						"scaleway_instance_private_network_interface.pni", "ip_ids",
						"scaleway_ipam_ip.ip1", "id", false),
					acctest.CheckResourceAttrPairInSet(
						"scaleway_instance_private_network_interface.pni", "ip_ids",
						"scaleway_ipam_ip.ip2", "id", false),
					acctest.CheckResourceAttrPairInSet(
						"scaleway_instance_private_network_interface.pni", "ip_ids",
						"scaleway_ipam_ip.ip3", "id", false),
					resource.TestCheckResourceAttrPair(
						"scaleway_instance_private_network_interface.pni", "project_id",
						"scaleway_instance_server.server", "project_id"),
					acctest.CheckResourceIDChanged("scaleway_instance_private_network_interface.pni", &pniID),
				),
			},
			{
				ResourceName:      "scaleway_instance_private_network_interface.pni",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccPrivateNetworkInterface_SecurityGroup(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	unchangedConfig := `
		resource "scaleway_vpc" "main" {
			name = "TestAccPrivateNetworkInterface_SecurityGroup"
		}

		resource "scaleway_vpc_private_network" "pn" {
			name = "TestAccPrivateNetworkInterface_SecurityGroup"
			vpc_id = scaleway_vpc.main.id
		}

		resource "scaleway_instance_server" "server" {
			image = "ubuntu_focal"
			type  = "DEV1-S"
		}
`

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			isPrivateNetworkInterfaceDestroyed(tt),
			vpcchecks.CheckVPCDestroy(tt),
			instancechecks.IsServerDestroyed(tt),
			isSecurityGroupDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: unchangedConfig + `
					resource "scaleway_instance_security_group" "sg01" {
						name = "TestAccPrivateNetworkInterface_SecurityGroup"
						tags = [ "sg01" ]
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
						security_group_id  = scaleway_instance_security_group.sg01.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "security_group_id",
						"scaleway_instance_security_group.sg01", "id"),
				),
			},
			{
				ResourceName:      "scaleway_instance_private_network_interface.pni",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: unchangedConfig + `
					resource "scaleway_instance_security_group" "sg01" {
						name = "TestAccPrivateNetworkInterface_SecurityGroup"
						tags = [ "sg01" ]
					}
					resource "scaleway_instance_security_group" "sg02" {
						name = "TestAccPrivateNetworkInterface_SecurityGroup"
						tags = [ "sg02" ]
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
						security_group_id  = scaleway_instance_security_group.sg02.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "security_group_id",
						"scaleway_instance_security_group.sg02", "id"),
				),
			},
			{
				Config: unchangedConfig + `
					resource "scaleway_instance_security_group" "sg02" {
						name = "TestAccPrivateNetworkInterface_SecurityGroup"
						tags = [ "sg02" ]
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						server_id          = scaleway_instance_server.server.id
						private_network_id = scaleway_vpc_private_network.pn.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckNoResourceAttr("scaleway_instance_private_network_interface.pni", "security_group_id"),
				),
			},
		},
	})
}

func TestAccPrivateNetworkInterface_UpdateServer(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	unchangedConfig := `
		resource "scaleway_vpc" "main" {
			name = "TestAccPrivateNetworkInterface_UpdateServer"
		}

		resource "scaleway_vpc_private_network" "pn" {
			name = "TestAccPrivateNetworkInterface_UpdateServer"
			vpc_id = scaleway_vpc.main.id
		}
`

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			isPrivateNetworkInterfaceDestroyed(tt),
			vpcchecks.CheckVPCDestroy(tt),
			instancechecks.IsServerDestroyed(tt),
			isSecurityGroupDestroyed(tt),
		),
		Steps: []resource.TestStep{
			{
				Config: unchangedConfig + fmt.Sprintf(`
					resource "scaleway_instance_server" "server1" {
						name = "TestAccPrivateNetworkInterface_UpdateServer_1"
						image = "%s"
						type  = "DEV1-S"
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						private_network_id = scaleway_vpc_private_network.pn.id
						server_id		   = scaleway_instance_server.server1.id
					}
				`, ubuntuJammyImageLabel),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "server_id",
						"scaleway_instance_server.server1", "id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id",
						"scaleway_vpc_private_network.pn", "project_id"),
				),
			},
			{
				Config: unchangedConfig + fmt.Sprintf(`
					resource "scaleway_instance_server" "server2" {
						name = "TestAccPrivateNetworkInterface_UpdateServer_2"
						image = "%s"
						type  = "DEV1-M"
					}

					resource "scaleway_instance_private_network_interface" "pni" {
						private_network_id = scaleway_vpc_private_network.pn.id
						server_id		   = scaleway_instance_server.server2.id
					}
				`, ubuntuFocalImageLabel),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "server_id",
						"scaleway_instance_server.server2", "id"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "status", "available"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id",
						"scaleway_vpc_private_network.pn", "project_id"),
				),
			},
			{
				Config: unchangedConfig + `
					resource "scaleway_instance_private_network_interface" "pni" {
						private_network_id = scaleway_vpc_private_network.pn.id
					}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrWith("scaleway_instance_private_network_interface.pni", "srn", acctest.CheckSRN("instance", "private-network-interfaces")),
					isPrivateNetworkInterfacePresent(tt, "scaleway_instance_private_network_interface.pni"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "private_network_id",
						"scaleway_vpc_private_network.pn", "id"),
					resource.TestCheckNoResourceAttr("scaleway_instance_private_network_interface.pni", "server_id"),
					resource.TestCheckResourceAttr("scaleway_instance_private_network_interface.pni", "status", "available"),
					resource.TestCheckResourceAttrPair("scaleway_instance_private_network_interface.pni", "project_id",
						"scaleway_vpc_private_network.pn", "project_id"),
				),
			},
		},
	})
}

func isPrivateNetworkInterfacePresent(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		instanceAPI, zone, pniID, err := instance.NewAPIV2WithZoneAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = instanceAPI.GetPrivateNetworkInterface(&instanceSDK.GetPrivateNetworkInterfaceRequest{
			PrivateNetworkInterfaceID: pniID,
			Zone:                      zone,
		})
		if err != nil {
			return err
		}

		return nil
	}
}

func isPrivateNetworkInterfaceDestroyed(tt *acctest.TestTools) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		ctx := context.Background()

		return retry.RetryContext(ctx, instancechecks.DestroyWaitTimeout, func() *retry.RetryError {
			for _, rs := range state.RootModule().Resources {
				if rs.Type != "scaleway_instance_private_network_interface" {
					continue
				}

				api, zone, pniID, err := instance.NewAPIV2WithZoneAndID(tt.Meta, rs.Primary.ID)
				if err != nil {
					return retry.NonRetryableError(err)
				}

				_, err = api.GetPrivateNetworkInterface(&instanceSDK.GetPrivateNetworkInterfaceRequest{
					PrivateNetworkInterfaceID: pniID,
					Zone:                      zone,
				})

				switch {
				case err == nil:
					return retry.RetryableError(fmt.Errorf("instance private network interface (%s) still exists", rs.Primary.ID))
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

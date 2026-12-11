package instance_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	instanceSDK "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance"
	instancechecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/instance/testfuncs"
	vpcchecks "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/vpc/testfuncs"
)

// testAccServerPrivateNICIDsConfig declares three private NICs created without server,
// one per private network, and a server that lists the given NICs in private_nic_ids.
func testAccServerPrivateNICIDsConfig(nics ...string) string {
	refs := make([]string, 0, len(nics))
	for _, n := range nics {
		refs = append(refs, fmt.Sprintf("scaleway_instance_private_nic.%s.id", n))
	}

	return testAccServerPrivateNICIDsBaseConfig() + fmt.Sprintf(`
		resource "scaleway_instance_server" "main" {
			name  = "tf-acc-server-private-nic-ids"
			image = "ubuntu_jammy"
			type  = "PLAY2-PICO"
			tags  = ["terraform-test", "scaleway_instance_server", "private_nic_ids"]

			private_nic_ids = [%s]
		}`, strings.Join(refs, ", "))
}

// testAccServerPrivateNICIDsBaseConfig declares the private networks and the private NICs, without server.
func testAccServerPrivateNICIDsBaseConfig() string {
	return `
		resource "scaleway_vpc" "main" {
			name = "tf-acc-server-private-nic-ids"
		}

		resource "scaleway_vpc_private_network" "a" {
			name   = "pn-server-private-nic-ids-a"
			vpc_id = scaleway_vpc.main.id
		}

		resource "scaleway_vpc_private_network" "b" {
			name   = "pn-server-private-nic-ids-b"
			vpc_id = scaleway_vpc.main.id
		}

		resource "scaleway_vpc_private_network" "c" {
			name   = "pn-server-private-nic-ids-c"
			vpc_id = scaleway_vpc.main.id
		}

		resource "scaleway_ipam_ip" "a" {
			source {
				private_network_id = scaleway_vpc_private_network.a.id
			}
		}

		resource "scaleway_instance_private_nic" "a" {
			private_network_id = scaleway_vpc_private_network.a.id
			ipam_ip_ids        = [scaleway_ipam_ip.a.id]
			tags               = ["terraform-test", "private-nic-ids"]
		}

		resource "scaleway_instance_private_nic" "b" {
			private_network_id = scaleway_vpc_private_network.b.id
		}

		resource "scaleway_instance_private_nic" "c" {
			private_network_id = scaleway_vpc_private_network.c.id
		}`
}

// isPrivateNICAttachedTo checks through the API that the private NIC is attached to the server,
// or detached when server is empty.
func isPrivateNICAttachedTo(tt *acctest.TestTools, nic, server string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		nicRS, ok := s.RootModule().Resources[nic]
		if !ok {
			return fmt.Errorf("resource not found: %s", nic)
		}

		api, zone, pnicID, _, err := instance.NewAPIV2WithZoneAndNestedID(tt.Meta, nicRS.Primary.ID)
		if err != nil {
			return err
		}

		pnic, err := api.GetPrivateNetworkInterface(&instanceSDK.GetPrivateNetworkInterfaceRequest{
			Zone:                      zone,
			PrivateNetworkInterfaceID: pnicID,
		})
		if err != nil {
			return err
		}

		expected := ""

		if server != "" {
			serverRS, ok := s.RootModule().Resources[server]
			if !ok {
				return fmt.Errorf("resource not found: %s", server)
			}

			expected = locality.ExpandID(serverRS.Primary.ID)
		}

		if pnic.ServerID != expected {
			return fmt.Errorf("private NIC %s: expected server %q, got %q", pnicID, expected, pnic.ServerID)
		}

		if pnic.Status != instanceSDK.PrivateNetworkInterfaceStatusAvailable {
			return fmt.Errorf("private NIC %s: expected status %s, got %s", pnicID, instanceSDK.PrivateNetworkInterfaceStatusAvailable, pnic.Status)
		}

		return nil
	}
}

func TestAccServer_PrivateNICIDs(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const server = "scaleway_instance_server.main"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			instancechecks.IsServerDestroyed(tt),
			isPrivateNICDestroyed(tt),
			vpcchecks.CheckPrivateNetworkDestroy(tt),
			vpcchecks.CheckVPCDestroy(tt),
		),
		Steps: []resource.TestStep{
			{
				// Create: the three NICs are attached before the server first boots.
				Config: testAccServerPrivateNICIDsConfig("a", "b", "c"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(server, "state", "started"),
					resource.TestCheckResourceAttr(server, "private_nic_ids.#", "3"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.0", "scaleway_instance_private_nic.a", "id"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.1", "scaleway_instance_private_nic.b", "id"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.2", "scaleway_instance_private_nic.c", "id"),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.a", server),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.b", server),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.c", server),
					resource.TestCheckResourceAttr("scaleway_instance_private_nic.a", "server_id", ""),
				),
			},
			{
				// Removing the middle element only detaches it; a and c stay attached.
				Config: testAccServerPrivateNICIDsConfig("a", "c"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(server, "private_nic_ids.#", "2"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.0", "scaleway_instance_private_nic.a", "id"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.1", "scaleway_instance_private_nic.c", "id"),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.a", server),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.b", ""),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.c", server),
				),
			},
			{
				// Hot change on the running server: c is detached, b is attached again.
				Config: testAccServerPrivateNICIDsConfig("b", "a"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(server, "state", "started"),
					resource.TestCheckResourceAttr(server, "private_nic_ids.#", "2"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.0", "scaleway_instance_private_nic.b", "id"),
					resource.TestCheckResourceAttrPair(server, "private_nic_ids.1", "scaleway_instance_private_nic.a", "id"),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.a", server),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.b", server),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.c", ""),
				),
			},
			{
				// Destroying the server detaches the listed NICs without deleting them.
				Config: testAccServerPrivateNICIDsBaseConfig(),
				Check: resource.ComposeTestCheckFunc(
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.a", ""),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.b", ""),
					isPrivateNICAttachedTo(tt, "scaleway_instance_private_nic.c", ""),
				),
			},
		},
	})
}

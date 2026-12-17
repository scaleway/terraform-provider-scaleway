---
subcategory: "Instances"
page_title: "Scaleway: scaleway_instance_private_network_interface"
---

# Resource: scaleway_instance_private_network_interface

Creates and manages Scaleway Instance Private Network Interfaces. For more information, see
the [API documentation](https://www.scaleway.com/en/developers/api/instance/#path-private-network-interfaces-list-all-private-network-interfaces).

## Example Usage

### Basic

```terraform
resource "scaleway_vpc" "vpc" {}
resource "scaleway_vpc_private_network" "pn" {
  vpc_id = scaleway_vpc.vpc.id
}

resource "scaleway_instance_server" "base" {
  image = "ubuntu_resolute"
  type  = "DEV1-S"
}

resource "scaleway_instance_private_network_interface" "pni" {
  server_id          = scaleway_instance_server.base.id
  private_network_id = scaleway_vpc_private_network.pn.id
}
```

### With IPAM IP IDs

```terraform
resource "scaleway_vpc" "vpc" {}
resource "scaleway_vpc_private_network" "pn" {
  vpc_id = scaleway_vpc.vpc.id
  ipv4_subnet {
    subnet = "172.16.64.0/22"
  }
}

resource "scaleway_ipam_ip" "ip01" {
  address = "172.16.64.7"
  source {
    private_network_id = scaleway_vpc_private_network.pn.id
  }
}

resource "scaleway_instance_server" "server" {
  image = "ubuntu_resolute"
  type  = "PLAY2-MICRO"
}

resource "scaleway_instance_private_network_interface" "pni" {
  private_network_id = scaleway_vpc_private_network.pn.id
  server_id          = scaleway_instance_server.server.id
  ip_ids = [
    scaleway_ipam_ip.ip01.id,
  ]
}
```


## Argument Reference

The following arguments are required:

- `private_network_id` - (Required) The ID of the private network attached to.

~> **Important:** Updates to `private_network_id` will destroy the resource before recreating it.

- `server_id` - (Optional) The ID of the server associated with the private network interface.
- `security_group_id` - (Optional) The ID of the security group associated with the private network interface.
- `ip_ids` - (Optional) The list of IDs of pre-reserved IPAM IP addresses to assign to the Instance in the requested private network.

~> **Important:** Updates to `ip_ids` will destroy the resource before recreating it.

- `tags` - (Optional) The tags associated with the private network interface.
- `zone` - (Optional, Computed, Defaults to [provider](../index.md#arguments-reference) `zone`) The [zone](../guides/regions_and_zones.md#zones) in which the server must be created.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the private network interface.

~> **Important:** Instance private network interfaces' IDs are [zoned](../guides/regions_and_zones.md#resource-ids), which means they are of the form `{zone}/{id}`, e.g. `fr-par-1/11111111-1111-1111-1111-111111111111`

- `mac_address` - The MAC address of the private network interface.
- `private_ips` - The list of private IPv4 and IPv6 addresses associated with the resource.
    - `id` - The ID of the IP address resource.
    - `address` - The private IP address.
- `status` - The status of the private network interface.
- `srn` - The Scaleway Resource Name (SRN) of the private network interface.

## Import

Private network interfaces can be imported using the `{zone}/{private_network_interface_id}`, e.g.

```bash
terraform import scaleway_instance_private_network_interface.pni fr-par-1/11111111-1111-1111-1111-111111111111
```

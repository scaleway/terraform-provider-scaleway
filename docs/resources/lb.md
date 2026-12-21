---
subcategory: "Load Balancers"
page_title: "Scaleway: scaleway_lb"
---

# Resource: scaleway_lb

Creates and manages Scaleway Load Balancers.

For more information, see the [main documentation](https://www.scaleway.com/en/docs/load-balancer/concepts/#load-balancers) or [API documentation](https://www.scaleway.com/en/developers/api/load-balancer/zoned-api/#path-load-balancer-list-load-balancers).

## Example Usage

### Basic

```terraform
resource "scaleway_ipam_ip" "main" {
  source {
    regional = true
  }
}

resource "scaleway_lb" "base" {
  ipam_ip_ids = [scaleway_ipam_ip.main.id]
  zone        = "fr-par-1"
  type        = "LB-S"
}
```

### Multi-AZ

A regional IPAM IP can be shared between two standalone Load Balancers in different zones

```terraform
resource "scaleway_ipam_ip" "shared" {
  source {
    regional = true
  }
}

resource "scaleway_lb" "main" {
  ipam_ip_ids = [scaleway_ipam_ip.shared.id]
  zone        = "fr-par-1"
  type        = "LB-S"
}

resource "scaleway_lb" "backup" {
  ipam_ip_ids = [scaleway_ipam_ip.shared.id]
  zone        = "fr-par-2"
  type        = "LB-S"
}
```

### With flexible IPs (deprecated)

```terraform
resource "scaleway_lb_ip" "main" {
  zone = "fr-par-1"
}

resource "scaleway_lb" "base" {
  ip_ids = [scaleway_lb_ip.main.id]
  zone   = scaleway_lb_ip.main.zone
  type   = "LB-S"
}
```

### Private LB

```terraform

resource "scaleway_lb" "base" {
  name               = "private-lb"
  type               = "LB-S"
  assign_flexible_ip = false
}
```

### With IPv6

```terraform
resource "scaleway_lb_ip" "v4" {
}
resource "scaleway_lb_ip" "v6" {
  is_ipv6 = true
}
resource "scaleway_lb" "main" {
  ip_ids = [scaleway_lb_ip.v4.id, scaleway_lb_ip.v6.id]
  name   = "ipv6-lb"
  type   = "LB-S"
}
```

### With IPAM IDs

```terraform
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

resource "scaleway_lb_ip" "v4" {
}

resource "scaleway_lb" "lb01" {
  ip_ids = [scaleway_lb_ip.v4.id]
  name   = "my-lb"
  type   = "LB-S"

  private_network {
    private_network_id = scaleway_vpc_private_network.pn01.id
    ipam_ids           = [scaleway_ipam_ip.ip01.id]
  }
}
```

## Argument Reference

The following arguments are supported:

- `ipam_ip_ids` - (Optional) The list of IPAM public IP IDs to attach to the Load Balancer. Use a [`scaleway_ipam_ip`](./ipam_ip.md) resource to book the IPs. A regional IPAM IP can be attached to Load Balancers in different zones (multi-AZ).

~> **Important:** Adding an IP to `ipam_ip_ids` attaches it in place, removing one will recreate the Load Balancer.

- `ip_ids` - (Deprecated) Please use `ipam_ip_ids`. The List of flexible IP IDs to attach to the Load Balancer.

~> **Important:** Make sure to use a [`scaleway_lb_ip`](./lb_ip.md) resource to create the IPs.

- `ip_id` - (Deprecated) Please use `ip_ids`. The ID of the associated Load Balancer IP. See below.

~> **Important:** Updates to `ip_id` will recreate the Load Balancer.

- `type` - (Required) The type of the Load Balancer. Please check the [migration section](#migration) to upgrade the type.
- `assign_flexible_ip` - (Deprecated) Please use `ipam_ip_ids`. Defines whether to automatically assign a flexible public IPv4 to the Load Balancer.
- `assign_flexible_ipv6` - (Deprecated) Please use `ipam_ip_ids`. Defines whether to automatically assign a flexible public IPv6 to the Load Balancer.
- `name` - (Optional) The name of the Load Balancer.
- `description` - (Optional) The description of the Load Balancer.
- `tags` - (Optional) The tags associated with the Load Balancer.
- `private_network` - (Optional) List of private network to connect with your load balancer.
    - `private_network_id` - (Required) The ID of the Private Network to attach to.
    - ~> **Important:** Updates to `private_network` will recreate the attachment.
    - `ipam_ids` - (Optional) IPAM ID of a pre-reserved IP address to assign to the Load Balancer on this Private Network.
- `external_private_networks` - (Defaults to `false`) A boolean to specify whether to use [lb_private_network](../resources/lb_private_network.md).
  If `external_private_networks` is set to `true`, `private_network` can not be set directly in the Load Balancer.
- `ssl_compatibility_level` - (Optional) Enforces minimal SSL version (in SSL/TLS offloading context). Please check [possible values](https://www.scaleway.com/en/developers/api/load-balancer/zoned-api/#path-load-balancer-create-a-load-balancer).
- `zone` - (Optional, Computed, Defaults to [provider](../index.md#arguments-reference) `zone`) The [zone](../guides/regions_and_zones.md#zones) of the Load Balancer.
- `project_id` - (Defaults to [provider](../index.md#arguments-reference) `project_id`) The ID of the Project the Load Balancer is associated with.
- `release_ip` - (Deprecated) The `release_ip` allow the release of the IP address associated with the Load Balancer.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the Load Balancer.

~> **Important:** Load Balancers IDs are [zoned](../guides/regions_and_zones.md#resource-ids), which means they are of the form `{zone}/{id}`, e.g. `fr-par-1/11111111-1111-1111-1111-111111111111`

- `ip_address` - The Load Balancer public IPv4 address.
- `ipv6_address` - The Load Balancer public IPv6 address.
- `private_network` - List of private networks connected to your load balancer.
    - `status` - The status of the private network connection.
    - `zone` - (Optional, Computed, Defaults to [provider](../index.md#arguments-reference) `zone`) The [zone](../guides/regions_and_zones.md#zones) in which the private network was created.
- `private_ips` - The list of private IPv4 and IPv6 addresses associated with the resource.
    - `id` - The ID of the IP address resource.
    - `address` - The private IP address.
- `organization_id` - The ID of the Organization ID the Load Balancer is associated with.
- `srn` - The Scaleway Resource Name (SRN) of the Load Balancer.

~> **Important:** `release_ip` will not be supported. This prevents the destruction of the IP from releasing a Load Balancer.
The `resource_lb_ip` will be the only resource that handles those IPs.

## Migration

In order to migrate to other Load Balancer types, you can check upwards or downwards migration via our CLI `scw lb lb-types list`.
This change will not recreate your Load Balancer.

Please check our [documentation](https://www.scaleway.com/en/developers/api/load-balancer/zoned-api/#path-load-balancer-migrate-a-load-balancer) for further details.

## Import

Load Balancers can be imported using `{zone}/{id}`, e.g.

```bash
terraform import scaleway_lb.main fr-par-1/11111111-1111-1111-1111-111111111111
```

Be aware that you will also need to import the `scaleway_lb_ip` resource.

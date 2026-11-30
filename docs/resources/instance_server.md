---
subcategory: "Instances"
page_title: "Scaleway: scaleway_instance_server"
---

# Resource: scaleway_instance_server

Creates and manages Scaleway compute Instances. For more information, see the [API documentation](https://www.scaleway.com/en/developers/api/instance/#path-instances-list-all-instances).

Please check our [FAQ - Instances](https://www.scaleway.com/en/docs/faq/instances).

## Example Usage

### Basic

```terraform
resource "scaleway_instance_ip" "public_ip" {}

resource "scaleway_instance_server" "web" {
  type  = "DEV1-S"
  image = "ubuntu_jammy"
  ip_id = scaleway_instance_ip.public_ip.id
}
```

### With additional volumes and tags

```terraform
resource "scaleway_block_volume" "data" {
  size_in_gb = 100
  iops       = 5000
}

resource "scaleway_instance_server" "web" {
  type  = "DEV1-S"
  image = "ubuntu_jammy"

  tags = ["hello", "public"]

  root_volume {
    delete_on_termination = false
  }

  additional_volume_ids = [scaleway_block_volume.data.id]
}
```

### With filesystem

```terraform
resource "scaleway_block_volume" "volume" {
  iops       = 15000
  size_in_gb = 15
}

resource "scaleway_file_filesystem" "terraform_instance_filesystem" {
  name       = "filesystem-instance-terraform"
  size_in_gb = 100
}

resource "scaleway_instance_server" "base" {
  type  = "POP2-HM-2C-16G"
  state = "started"
  tags  = ["terraform-test", "scaleway_instance_server", "state"]
  root_volume {
    volume_type = "sbs_volume"
    volume_id   = scaleway_block_volume.volume.id
  }
  filesystems {
    filesystem_id = scaleway_file_filesystem.terraform_instance_filesystem.id
  }
}
```

### With a reserved IP

```terraform
resource "scaleway_instance_ip" "ip" {}

resource "scaleway_instance_server" "web" {
  type  = "DEV1-S"
  image = "f974feac-abae-4365-b988-8ec7d1cec10d"

  tags = ["hello", "public"]

  ip_id = scaleway_instance_ip.ip.id
}
```

### With security group

```terraform
resource "scaleway_instance_security_group" "www" {
  inbound_default_policy  = "drop"
  outbound_default_policy = "accept"

  inbound_rule {
    action = "accept"
    port   = "22"
    ip     = "212.47.225.64"
  }

  inbound_rule {
    action = "accept"
    port   = "80"
  }

  inbound_rule {
    action = "accept"
    port   = "443"
  }

  outbound_rule {
    action   = "drop"
    ip_range = "10.20.0.0/24"
  }
}

resource "scaleway_instance_server" "web" {
  type  = "DEV1-S"
  image = "ubuntu_jammy"

  security_group_id = scaleway_instance_security_group.www.id
}
```

### With user data and cloud-init

```terraform
resource "scaleway_instance_server" "web" {
  type  = "DEV1-S"
  image = "ubuntu_jammy"

  user_data = {
    foo        = "bar"
    cloud-init = file("${path.module}/cloud-init.yml")
  }
}
```

### With private network

```terraform
resource "scaleway_vpc_private_network" "pn01" {
  name = "private_network_instance"
}

resource "scaleway_instance_server" "base" {
  image = "ubuntu_jammy"
  type  = "DEV1-S"

  private_network {
    pn_id = scaleway_vpc_private_network.pn01.id
  }
}
```

### With existing private NICs

```terraform
resource "scaleway_vpc_private_network" "pn01" {
  name = "private_network_instance"
}

resource "scaleway_ipam_ip" "ip01" {
  source {
    private_network_id = scaleway_vpc_private_network.pn01.id
  }
}

resource "scaleway_instance_private_nic" "pnic01" {
  private_network_id = scaleway_vpc_private_network.pn01.id
  ipam_ip_ids        = [scaleway_ipam_ip.ip01.id]
}

resource "scaleway_instance_server" "base" {
  image = "ubuntu_jammy"
  type  = "DEV1-S"

  private_nic_ids = [scaleway_instance_private_nic.pnic01.id]
}
```

### Root volume configuration

#### Resized block volume with installed image

```terraform
resource "scaleway_instance_server" "image" {
  type  = "PRO2-XXS"
  image = "ubuntu_jammy"
  root_volume {
    size_in_gb = 100
  }
}
```

#### From snapshot

```terraform
data "scaleway_block_snapshot" "snapshot" {
  name = "my_snapshot"
}

resource "scaleway_block_volume" "from_snapshot" {
  snapshot_id = data.scaleway_block_snapshot.snapshot.id
  iops        = 5000
}

resource "scaleway_instance_server" "from_snapshot" {
  type = "PRO2-XXS"
  root_volume {
    volume_id   = scaleway_block_volume.from_snapshot.id
    volume_type = "sbs_volume"
  }
}
```

#### Using Scaleway Block Storage (SBS) volume

```terraform
resource "scaleway_instance_server" "server" {
  type  = "PLAY2-MICRO"
  image = "ubuntu_jammy"
  root_volume {
    volume_type = "sbs_volume"
    sbs_iops    = 15000
    size_in_gb  = 50
  }
}
```

## Argument Reference

The following arguments are supported:

- `type` - (Required) The commercial type of the server.
You find all the available types on the [pricing page](https://www.scaleway.com/en/pricing/).
Updates to this field will migrate the server, local storage constraint must be respected. [More info](https://www.scaleway.com/en/docs/compute/instances/api-cli/migrating-instances/).
Use `replace_on_type_change` to trigger replacement instead of migration.

~> **Important:** If `type` change and migration occurs, the server will be stopped and changed backed to its original state. It will be started again if it was running.

- `image` - (Optional) The UUID or the label of the base image used by the server. You can use [this endpoint](https://www.scaleway.com/en/developers/api/marketplace/#path-marketplace-images-list-marketplace-images)
to find either the right `label` or the right local image `ID` for a given `type`. Optional when creating an instance with an existing root volume.

You can check the available labels with our [CLI](https://www.scaleway.com/en/docs/compute/instances/api-cli/creating-managing-instances-with-cliv2/). ```scw marketplace image list```

To retrieve more information by label please use: ```scw marketplace image get label=<LABEL>```

To obtain a local-image UUID from a label, please use: ```scw marketplace local-image list image-label=<LABEL>```

- `name` - (Optional) The name of the server.

- `tags` - (Optional) The tags associated with the server.

- `security_group_id` - (Optional) The [security group](https://www.scaleway.com/en/developers/api/instance/#path-security-groups-update-a-security-group9) the server is attached to.

~> **Important:** If you don't specify a security group, a default one will be created, which won't be tracked by Terraform unless you import it.

- `placement_group_id` - (Optional) The [placement group](<https://www.scaleway.com/en/developers/api/instance/#path-security-groups-update-a-security-group> the server is attached to.

~> **Important:** When updating `placement_group_id` the `state` must be set to `stopped`, otherwise it will fail.

- `root_volume` - (Optional) Root [volume](https://www.scaleway.com/en/developers/api/instance/#path-volume-types-list-volume-types) attached to the server on creation.
    - `name` - (Optional) Name of the root volume.
    - `volume_id` - (Optional) The volume ID of the root volume of the server, allows you to create server with an existing volume. If empty, will be computed to a created volume ID.
    - `size_in_gb` - (Required) Size of the root volume in gigabytes.
      To find the right size use [this endpoint](https://www.scaleway.com/en/developers/api/instance/#path-instances-list-all-instances) and
      check the `volumes_constraint.{min|max}_size` (in bytes) for your `commercial_type`.
      Depending on `volume_type`, updates to this field may recreate a new resource.
    - `volume_type` - (Optional) Volume type of root volume, can be `l_ssd` or `sbs_volume`, default value depends on server type
    - `delete_on_termination` - (Defaults to `true`) Forces deletion of the root volume on instance termination.
    - `sbs_iops` - (Optional) Choose IOPS of your sbs volume, has to be used with `sbs_volume` for root volume type.

~> **Important:** It is not possible to change `root_volume.size_in_gb` for local volumes (`l_ssd`). Changes to this field will recreate the server.
It is possible to increase `root_volume.size_in_gb` for SBS volumes, but they cannot be resized down without recreating the server.

- `additional_volume_ids` - (Optional) The [additional volumes](https://www.scaleway.com/en/developers/api/instance/#path-volume-types-list-volume-types)
attached to the server. Updates to this field will trigger a stop/start of the server.

~> **Important:** If this field contains local volumes, the `state` must be set to `stopped`, otherwise it will fail.

~> **Important:** If this field contains local volumes, you have to first detach them, in one apply, and then delete the volume in another apply.

- `filesystems` - (Optional) List of filesystems attached to the server.
    - `filesystem_id` - (Optional) The unique ID of the filesystem attached to the server.

- `ip_id` - (Optional) The ID of the reserved IP that is attached to the server.

- `ip_ids` - (Optional) List of ID of reserved IPs that are attached to the server. Cannot be used with `ip_id`.

~> `ip_id` to `ip_ids` migration: if moving the ip from the old `ip_id` field to the new `ip_ids`, it should not detach the ip.

- `enable_dynamic_ip` - (Defaults to `false`) If true a dynamic IP will be attached to the server.

- `state` - (Defaults to `started`) The state of the server. Possible values are: `started`, `stopped` or `standby`.

- `user_data` - (Optional) The user data associated with the server.
  Use the `cloud-init` key to use [cloud-init](https://cloudinit.readthedocs.io/en/latest/) on your instance.
  You can define values using:
    - string
    - UTF-8 encoded file content using [file](https://www.terraform.io/language/functions/file)
    - Binary files using [filebase64](https://www.terraform.io/language/functions/filebase64).

- `private_network` - (Optional) The private network associated with the server.
  Use the `pn_id` key to attach a [private_network](https://www.scaleway.com/en/developers/api/instance/#path-private-nics-list-all-private-nics) on your instance.

- `private_nic_ids` - (Optional) The IDs of existing [private NICs](instance_private_nic.md) to attach to the server, created without `server_id`.
  On creation, they are attached while the server is still stopped, in list order, so they are present on first boot.
  Removing an ID detaches that private NIC without deleting it, and destroying the server detaches them all before termination.

~> **Important:** A private NIC listed in `private_nic_ids` must not set `server_id`, must be in the same project as the server, and must not be on a private network already declared in a `private_network` block of the same server. A private NIC created without `server_id` and without `project_id` takes the provider default project: set `project_id` on the private NIC when the server sets another one.

- `private_ips` - The list of private IPv4 and IPv6 addresses associated with the resource.
    - `id` - The ID of the IP address resource.
    - `address` - The private IP address.

- `boot_type` - The boot Type of the server. Possible values are: `local`, `bootscript` or `rescue`.

- `replace_on_type_change` - (Defaults to false) If true, the server will be replaced if `type` is changed. Otherwise, the server will migrate.

- `protected` - (Optional) Set to true to activate server protection option.

- `admin_password_encryption_ssh_key_id` - (Optional) The ID of the SSH RSA key that will be used to encrypt the initial admin password for OS requiring it.
  Mandatory for Windows OS. The public_key value of this key is used to encrypt the admin password.
  When set to an empty string, it resets this value and admin_password_encrypted_value to an empty string so a new password may be generated.

- `zone` - (Optional, Computed, Defaults to [provider](../index.md#arguments-reference) `zone`) The [zone](../guides/regions_and_zones.md#zones) in which the server should be created.

- `project_id` - (Defaults to [provider](../index.md#arguments-reference) `project_id`) The ID of the project the server is associated with.

## Private Network

~> **Important:** Updates to `private_network` will recreate a new private network interface.

-> **Note:** On creation, the private network interfaces declared in `private_network` are attached while the server is still stopped, before it reaches its target `state`. They are present on first boot, so cloud-init and DHCP can use them.

- `pn_id` - (Required) The private network ID where to connect.
- `mac_address` The private NIC MAC address.
- `status` The private NIC state.
- `zone` - (Optional, Computed, Defaults to [provider](../index.md#arguments-reference) `zone`) The [zone](../guides/regions_and_zones.md#zones) in which the server must be created.

~> **Important:** You can only attach an instance in the same [zone](../guides/regions_and_zones.md#zones) as a private network.
~> **Important:** Instance supports a maximum of 8 different private networks.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the server.

~> **Important:** Instance servers' IDs are [zoned](../guides/regions_and_zones.md#resource-ids), which means they are of the form `{zone}/{id}`, e.g. `fr-par-1/11111111-1111-1111-1111-111111111111`

- `placement_group_policy_respected` - (Deprecated) Always false, use [instance_placement_group resource](instance_placement_group.md) to known when the placement group policy is respected.
- `root_volume`
    - `volume_id` - The volume ID of the root volume of the server.
- `filesystem`
    - `state` - The current status of the filesystem (e.g., attached, detached).
- `public_ips` - The list of public IPs of the server.
    - `id` - The ID of the IP.
    - `address` - The address of the IP.
    - `gateway` - The IP of the Gateway associated with the IP.
    - `netmask` - The CIDR netmask of the IP.
    - `family` - The IP address' family.
    - `dynamic` - Whether the IP is dynamic.
    - `provisioning_mode` - The provisioning mode of the IP
- `private_ips` - The list of private IPs of the server.
    - `id` - The ID of the IP.
    - `address` - The address of the IP.
- `boot_type` - The boot Type of the server. Possible values are: `local`, `bootscript` or `rescue`.
- `organization_id` - The organization ID the server is associated with.
- `srn` - The Scaleway Resource Name (SRN) of the server.

## Import

Instance servers can be imported using the `{zone}/{id}`, e.g.

```bash
terraform import scaleway_instance_server.web fr-par-1/11111111-1111-1111-1111-111111111111
```

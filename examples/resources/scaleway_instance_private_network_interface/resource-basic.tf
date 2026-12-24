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

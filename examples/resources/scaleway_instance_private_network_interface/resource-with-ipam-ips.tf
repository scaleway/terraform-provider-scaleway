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

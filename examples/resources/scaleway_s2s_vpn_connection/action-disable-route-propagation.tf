action "scaleway_s2s_vpn_connection_disable_route_propagation" "main" {
  config {
    connection_id = scaleway_s2s_vpn_connection.main.id
  }
}

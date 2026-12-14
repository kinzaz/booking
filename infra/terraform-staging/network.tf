resource "openstack_networking_network_v2" "staging_api" {
  name = "tickets-staging-api-net"
}

resource "openstack_networking_subnet_v2" "staging_api" {
  name        = "tickets-staging-api-subnet"
  network_id  = openstack_networking_network_v2.staging_api.id
  cidr        = "10.30.0.0/24"
  ip_version  = 4
  enable_dhcp = true

  allocation_pool {
    start = "10.30.0.2"
    end   = "10.30.0.252"
  }

  # A gateway is needed to route traffic from the week 20 Kubernetes subnet.
  # Existing staging VM interfaces use no DHCP routes on this network.
  gateway_ip = "10.30.0.253"
}

output "staging_api_network_id" {
  description = "Private network for the staging API VM experiment"
  value       = openstack_networking_network_v2.staging_api.id
}

output "staging_api_subnet_id" {
  description = "Private subnet for the staging API VM experiment"
  value       = openstack_networking_subnet_v2.staging_api.id
}

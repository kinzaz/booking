resource "openstack_networking_network_v2" "staging_api" {
  name = "tickets-staging-api-net"
}

resource "openstack_networking_subnet_v2" "staging_api" {
  name        = "tickets-staging-api-subnet"
  network_id  = openstack_networking_network_v2.staging_api.id
  cidr        = "10.30.0.0/24"
  ip_version  = 4
  enable_dhcp = true

  # This is an additional interface for API-to-DB traffic, not a new default route.
  no_gateway = true
}

output "staging_api_network_id" {
  description = "Private network for the staging API VM experiment"
  value       = openstack_networking_network_v2.staging_api.id
}

output "staging_api_subnet_id" {
  description = "Private subnet for the staging API VM experiment"
  value       = openstack_networking_subnet_v2.staging_api.id
}

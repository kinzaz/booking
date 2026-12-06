variable "staging_server_id" {
  description = "Existing staging VM; this root manages only its additional private interface"
  type        = string
  default     = "6c245f51-cf97-4d0d-8c49-1f21177cce51"
}

resource "openstack_networking_secgroup_v2" "staging_private" {
  name        = "tickets-staging-private"
  description = "Additional staging interface; application access is added separately"
}

resource "openstack_networking_secgroup_rule_v2" "staging_private_icmp" {
  security_group_id = openstack_networking_secgroup_v2.staging_private.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "icmp"
  remote_ip_prefix  = openstack_networking_subnet_v2.staging_api.cidr
}

resource "openstack_networking_port_v2" "staging_private" {
  name               = "tickets-staging-private-port"
  network_id         = openstack_networking_network_v2.staging_api.id
  security_group_ids = [openstack_networking_secgroup_v2.staging_private.id]

  fixed_ip {
    subnet_id  = openstack_networking_subnet_v2.staging_api.id
    ip_address = "10.30.0.10"
  }
}

resource "openstack_compute_interface_attach_v2" "staging_private" {
  instance_id = var.staging_server_id
  port_id     = openstack_networking_port_v2.staging_private.id
}

output "staging_private_ip" {
  description = "Private address of the existing staging VM"
  value       = one(openstack_networking_port_v2.staging_private.all_fixed_ips)
}

output "staging_private_port_id" {
  description = "Additional private port attached to the existing staging VM"
  value       = openstack_networking_port_v2.staging_private.id
}

resource "openstack_networking_secgroup_rule_v2" "staging_private_api_dependencies" {
  for_each          = toset(["5432", "4317"])
  security_group_id = openstack_networking_secgroup_v2.staging_private.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = tonumber(each.value)
  port_range_max    = tonumber(each.value)
  remote_ip_prefix  = "10.30.0.20/32"
}

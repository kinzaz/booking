output "staging_host_name" {
  value = "tickets-test"
}

data "openstack_networking_secgroup_v2" "staging" {
  name = "default"
}
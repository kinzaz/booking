resource "openstack_networking_secgroup_v2" "lab_vm" {
  name        = "tickets-lab-vm"
  description = "Access rules for the Terraform lab VM"
}

variable "ssh_source_ipv4" {
  type        = string
  description = "IPv4 address allowed to connect to the lab VM over SSH"
}

resource "openstack_networking_secgroup_rule_v2" "ssh_from_mac" {
  security_group_id = openstack_networking_secgroup_v2.lab_vm.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = 22
  port_range_max    = 22
  remote_ip_prefix  = "${var.ssh_source_ipv4}/32"
}

resource "openstack_networking_secgroup_rule_v2" "ssh_from_any_ipv4" {
  security_group_id = openstack_networking_secgroup_v2.lab_vm.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = 22
  port_range_max    = 22
  remote_ip_prefix  = "0.0.0.0/0"
}

resource "openstack_networking_secgroup_rule_v2" "http_from_any_ipv4" {
  security_group_id = openstack_networking_secgroup_v2.lab_vm.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = 80
  port_range_max    = 80
  remote_ip_prefix  = "0.0.0.0/0"
}

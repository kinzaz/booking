resource "openstack_networking_network_v2" "lab" {
  name = "tickets-lab-net"
}

resource "openstack_networking_subnet_v2" "lab" {
  name       = "tickets-lab-subnet"
  network_id = openstack_networking_network_v2.lab.id
  cidr       = "10.20.0.0/24"
  ip_version = 4
}

resource "openstack_networking_network_v2" "import_lab" {
  name = "tickets-import-lab"
}

import {
  to = openstack_networking_network_v2.import_lab
  id = "9bf6a944-7a5d-4c69-a025-377bde118342"
}

resource "openstack_networking_port_v2" "lab_vm" {
  name               = "tickets-lab-vm-port"
  network_id         = openstack_networking_network_v2.lab.id
  security_group_ids = [openstack_networking_secgroup_v2.lab_vm.id]

  fixed_ip {
    subnet_id = openstack_networking_subnet_v2.lab.id
  }
}

data "openstack_networking_network_v2" "external" {
  external = true
}

resource "openstack_networking_router_v2" "lab" {
  name                = "tickets-lab-router"
  external_network_id = data.openstack_networking_network_v2.external.id
}

resource "openstack_networking_router_interface_v2" "lab" {
  router_id = openstack_networking_router_v2.lab.id
  subnet_id = openstack_networking_subnet_v2.lab.id
}

resource "openstack_networking_floatingip_v2" "lab" {
  pool    = data.openstack_networking_network_v2.external.name
  port_id = openstack_networking_port_v2.lab_vm.id

  depends_on = [openstack_networking_router_interface_v2.lab]
}

output "lab_public_ip" {
  value = openstack_networking_floatingip_v2.lab.address
}
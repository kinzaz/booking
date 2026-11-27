resource "openstack_networking_network_v2" "lab" {
  name = "tickets-lab-net"
}

resource "openstack_networking_subnet_v2" "lab" {
  name       = "tickets-lab-subnet"
  network_id = openstack_networking_network_v2.lab.id
  cidr       = "10.20.0.0/24"
  ip_version = 4
}
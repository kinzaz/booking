data "twc_dns_zone" "lab" {
  name = "test-stand.fun"
}

resource "twc_dns_rr" "lab" {
  zone_id = data.twc_dns_zone.lab.id
  name    = "tickets-iac"
  type    = "A"
  value   = openstack_networking_floatingip_v2.lab.address
}
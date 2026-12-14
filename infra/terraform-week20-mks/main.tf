locals {
  project_id = "f272d78374a04f50a9bbcc6214873c21"
  region     = "ru-3"
}

# Keep the lab network and cluster in this state. Existing staging resources
# are referenced only by documentation, not managed by this Terraform root.
resource "openstack_networking_network_v2" "mks" {
  name           = "tickets-week20-net"
  admin_state_up = true
}

resource "openstack_networking_subnet_v2" "mks" {
  name            = "tickets-week20-nodes"
  network_id      = openstack_networking_network_v2.mks.id
  cidr            = "10.31.0.0/24"
  ip_version      = 4
  enable_dhcp     = false
  dns_nameservers = ["188.93.16.19", "188.93.17.19"]
}

data "openstack_networking_network_v2" "external" {
  external = true
}

resource "openstack_networking_router_v2" "mks" {
  name                = "tickets-week20-router"
  external_network_id = data.openstack_networking_network_v2.external.id
}

resource "openstack_networking_router_interface_v2" "mks" {
  router_id = openstack_networking_router_v2.mks.id
  subnet_id = openstack_networking_subnet_v2.mks.id
}

data "openstack_networking_subnet_v2" "staging_api" {
  name = "tickets-staging-api-subnet"
}

resource "openstack_networking_router_interface_v2" "staging_api" {
  router_id = openstack_networking_router_v2.mks.id
  subnet_id = data.openstack_networking_subnet_v2.staging_api.id
}

resource "selectel_mks_cluster_v1" "mks" {
  name                              = "tickets-week20"
  project_id                        = local.project_id
  region                            = local.region
  kube_version                      = "1.36.6"
  cluster_type                      = "BASIC"
  private_kube_api                  = false
  cni_type                          = "CALICO"
  enable_patch_version_auto_upgrade = false
  network_id                        = openstack_networking_network_v2.mks.id
  subnet_id                         = openstack_networking_subnet_v2.mks.id
  maintenance_window_start          = "01:00:00"

  depends_on = [openstack_networking_router_interface_v2.mks]
}

resource "selectel_mks_nodegroup_v1" "mks" {
  cluster_id                   = selectel_mks_cluster_v1.mks.id
  project_id                   = local.project_id
  region                       = local.region
  availability_zone            = "ru-3b"
  nodes_count                  = 1
  cpus                         = 2
  ram_mb                       = 4096
  volume_gb                    = 20
  volume_type                  = "basic.ru-3b"
  install_nvidia_device_plugin = false
}

output "cluster_id" {
  value = selectel_mks_cluster_v1.mks.id
}

output "kube_api_ip" {
  value = selectel_mks_cluster_v1.mks.kube_api_ip
}

output "node_subnet_cidr" {
  value = openstack_networking_subnet_v2.mks.cidr
}

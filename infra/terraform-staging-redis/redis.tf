locals {
  project_id = "f272d78374a04f50a9bbcc6214873c21"
  region     = "ru-3"
}

variable "staging_redis_password" {
  description = "Redis password supplied by scripts/terraform; never commit it"
  type        = string
  sensitive   = true
}

# Read the subnet managed by the staging root, without putting PostgreSQL or VMs
# in this root's state. Destroying this root affects only its own resources.
data "terraform_remote_state" "staging" {
  backend = "s3"
  config = {
    bucket = "tickets-tfstate-lab-1"
    key    = "staging/terraform.tfstate"
    region = "ru-3"
    endpoints = {
      s3 = "https://s3.ru-3.storage.selcloud.ru"
    }
    skip_region_validation      = true
    skip_credentials_validation = true
    skip_requesting_account_id  = true
    skip_metadata_api_check     = true
    skip_s3_checksum            = true
  }
}

data "selectel_dbaas_datastore_type_v1" "redis" {
  project_id = local.project_id
  region     = local.region

  filter {
    engine  = "redis"
    version = "8"
  }
}

data "selectel_dbaas_flavor_v1" "redis_minimum" {
  project_id = local.project_id
  region     = local.region

  filter {
    datastore_type_id = one(data.selectel_dbaas_datastore_type_v1.redis.datastore_types).id
    fl_size           = "standard"
    vcpus             = 2
    ram               = 4096
    disk              = 30
  }
}

resource "openstack_networking_secgroup_v2" "redis" {
  name        = "tickets-staging-redis"
  description = "Managed Redis TLS from the two staging VMs"
}

resource "openstack_networking_secgroup_rule_v2" "redis_tls" {
  for_each = {
    main_vm = "10.30.0.10/32"
    api_vm  = "10.30.0.20/32"
  }

  security_group_id = openstack_networking_secgroup_v2.redis.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = 6380
  port_range_max    = 6380
  remote_ip_prefix  = each.value
}

resource "selectel_dbaas_redis_datastore_v1" "staging" {
  name            = "tickets-staging-redis"
  project_id      = local.project_id
  region          = local.region
  type_id         = one(data.selectel_dbaas_datastore_type_v1.redis.datastore_types).id
  flavor_id       = one(data.selectel_dbaas_flavor_v1.redis_minimum.flavors).id
  node_count      = 1
  subnet_id       = data.terraform_remote_state.staging.outputs.staging_api_subnet_id
  security_groups = [openstack_networking_secgroup_v2.redis.id]
  redis_password  = var.staging_redis_password

  backup_retention_days = 7

  depends_on = [openstack_networking_secgroup_rule_v2.redis_tls]
}

output "staging_redis_connections" {
  description = "Redis endpoints; use TLS port 6380 with certificate validation"
  value       = selectel_dbaas_redis_datastore_v1.staging.connections
}

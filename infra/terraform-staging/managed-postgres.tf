resource "openstack_networking_secgroup_v2" "staging_postgres" {
  name        = "tickets-staging-postgres"
  description = "PostgreSQL access from the two staging VMs"
}

resource "openstack_networking_secgroup_rule_v2" "staging_postgres" {
  for_each = {
    main_vm   = "10.30.0.10/32"
    api_vm    = "10.30.0.20/32"
    k8s_nodes = "10.31.0.0/24"
  }

  security_group_id = openstack_networking_secgroup_v2.staging_postgres.id

  direction        = "ingress"
  ethertype        = "IPv4"
  protocol         = "tcp"
  port_range_min   = 5432
  port_range_max   = 5432
  remote_ip_prefix = each.value
}

resource "selectel_dbaas_postgresql_datastore_v1" "staging" {
  name       = "tickets-staging-postgres"
  project_id = "f272d78374a04f50a9bbcc6214873c21"
  region     = "ru-3"

  type_id = one(
    data.selectel_dbaas_datastore_type_v1.staging_postgres.datastore_types
  ).id

  flavor_id = one(
    data.selectel_dbaas_flavor_v1.staging_postgres_minimum.flavors
  ).id

  node_count = 1

  subnet_id = openstack_networking_subnet_v2.staging_api.id

  security_groups = [
    openstack_networking_secgroup_v2.staging_postgres.id
  ]

  config = {
    max_connections = "100"
  }

  backup_retention_days = 7

  depends_on = [
    openstack_networking_secgroup_rule_v2.staging_postgres
  ]
}

output "staging_postgres_connections" {
  description = "Managed PostgreSQL connection addresses"
  value       = selectel_dbaas_postgresql_datastore_v1.staging.connections
}

variable "staging_postgres_owner_password" {
  description = "Password for the managed PostgreSQL database owner"
  type        = string
  sensitive   = true
}

resource "selectel_dbaas_user_v1" "staging_tickets_owner" {
  name         = "tickets"
  datastore_id = selectel_dbaas_postgresql_datastore_v1.staging.id
  project_id   = "f272d78374a04f50a9bbcc6214873c21"
  region       = "ru-3"
  password     = var.staging_postgres_owner_password
}

resource "selectel_dbaas_postgresql_database_v1" "staging_tickets" {
  name         = "tickets"
  datastore_id = selectel_dbaas_postgresql_datastore_v1.staging.id
  owner_id     = selectel_dbaas_user_v1.staging_tickets_owner.id
  project_id   = "f272d78374a04f50a9bbcc6214873c21"
  region       = "ru-3"
}

variable "staging_postgres_app_password" {
  description = "Password for the managed PostgreSQL application user"
  type        = string
  sensitive   = true
}

resource "selectel_dbaas_user_v1" "staging_tickets_app" {
  name         = "tickets_app"
  datastore_id = selectel_dbaas_postgresql_datastore_v1.staging.id
  project_id   = "f272d78374a04f50a9bbcc6214873c21"
  region       = "ru-3"
  password     = var.staging_postgres_app_password
}

resource "selectel_dbaas_grant_v1" "staging_tickets_app" {
  datastore_id = selectel_dbaas_postgresql_datastore_v1.staging.id
  database_id  = selectel_dbaas_postgresql_database_v1.staging_tickets.id
  user_id      = selectel_dbaas_user_v1.staging_tickets_app.id
  project_id   = "f272d78374a04f50a9bbcc6214873c21"
  region       = "ru-3"
}

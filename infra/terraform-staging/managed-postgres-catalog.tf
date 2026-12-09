# Read-only catalog lookup for week 16. This file creates no cloud resources.
data "selectel_dbaas_datastore_type_v1" "staging_postgres" {
  project_id = "f272d78374a04f50a9bbcc6214873c21"
  region     = "ru-3"

  filter {
    engine  = "postgresql"
    version = "16"
  }
}

data "selectel_dbaas_flavor_v1" "staging_postgres_minimum" {
  project_id = "f272d78374a04f50a9bbcc6214873c21"
  region     = "ru-3"

  filter {
    datastore_type_id = one(data.selectel_dbaas_datastore_type_v1.staging_postgres.datastore_types).id
    vcpus             = 2
    ram               = 4096
    disk              = 32
  }
}

output "staging_postgres_catalog" {
  description = "Read-only PostgreSQL 16 types and minimum flavors; no cluster is created"
  value = {
    types = data.selectel_dbaas_datastore_type_v1.staging_postgres.datastore_types
    flavors = [for flavor in data.selectel_dbaas_flavor_v1.staging_postgres_minimum.flavors : {
      id      = flavor.id
      name    = flavor.name
      family  = flavor.fl_size
      vcpus   = flavor.vcpus
      ram_mb  = flavor.ram
      disk_gb = flavor.disk
    }]
  }
}

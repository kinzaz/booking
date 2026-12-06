terraform {
  required_providers {
    selectel = {
      source  = "selectel/selectel"
      version = "8.6.0"
    }
    openstack = {
      source  = "terraform-provider-openstack/openstack"
      version = "3.4.0"
    }
  }
}

variable "selectel_password" {
  description = "Service user password supplied by scripts/terraform"
  type        = string
  sensitive   = true
}

provider "selectel" {
  domain_name = "274400"
  username    = "terraform-lab"
  password    = var.selectel_password
  auth_region = "ru-3"
  auth_url    = "https://cloud.api.selcloud.ru/identity/v3/"
}

terraform {
  required_providers {
    selectel = {
      source  = "selectel/selectel"
      version = "~> 8.6.0"
    }

    openstack = {
      source  = "terraform-provider-openstack/openstack"
      version = "3.4.0"
    }

    twc = {
      source  = "timeweb-cloud/timeweb-cloud"
      version = "1.8.4"
    }

    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

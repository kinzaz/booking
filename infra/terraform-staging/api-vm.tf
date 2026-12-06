data "openstack_images_image_v2" "api_vm" {
  name        = "Ubuntu 24.04 LTS 64-bit"
  visibility  = "public"
  most_recent = true
}

data "openstack_compute_flavor_v2" "api_vm" {
  flavor_id = "9012"
}

variable "api_vm_ssh_public_key_path" {
  description = "Existing public SSH key to register for the Terraform service user"
  type        = string
  default     = "~/.ssh/id_ed25519.pub"
}

resource "openstack_compute_keypair_v2" "api_vm" {
  name       = "tickets-staging-api-ssh"
  public_key = trimspace(file(pathexpand(var.api_vm_ssh_public_key_path)))
}

resource "openstack_networking_secgroup_v2" "api_vm_public" {
  name        = "tickets-staging-api-public"
  description = "Outbound internet access; no public ingress rules"
}

resource "openstack_networking_secgroup_v2" "api_vm_private" {
  name        = "tickets-staging-api-private"
  description = "API and SSH reachable only from the main staging VM"
}

resource "openstack_networking_secgroup_rule_v2" "api_vm_from_staging" {
  for_each = {
    ssh = 22
    api = 8080
  }

  security_group_id = openstack_networking_secgroup_v2.api_vm_private.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "tcp"
  port_range_min    = each.value
  port_range_max    = each.value
  remote_ip_prefix  = "10.30.0.10/32"
}

resource "openstack_networking_secgroup_rule_v2" "api_vm_icmp" {
  security_group_id = openstack_networking_secgroup_v2.api_vm_private.id
  direction         = "ingress"
  ethertype         = "IPv4"
  protocol          = "icmp"
  remote_ip_prefix  = openstack_networking_subnet_v2.staging_api.cidr
}

resource "selectel_vpc_public_port_v1" "api_vm" {
  project_id         = "f272d78374a04f50a9bbcc6214873c21"
  region             = "ru-3"
  description        = "Outbound internet for tickets-staging-api2"
  security_group_ids = [openstack_networking_secgroup_v2.api_vm_public.id]
}

resource "openstack_networking_port_v2" "api_vm_private" {
  name               = "tickets-staging-api2-private"
  network_id         = openstack_networking_network_v2.staging_api.id
  security_group_ids = [openstack_networking_secgroup_v2.api_vm_private.id]

  fixed_ip {
    subnet_id  = openstack_networking_subnet_v2.staging_api.id
    ip_address = "10.30.0.20"
  }
}

resource "openstack_blockstorage_volume_v3" "api_vm_boot" {
  name              = "tickets-staging-api2-boot"
  size              = 20
  volume_type       = "basic.ru-3b"
  availability_zone = "ru-3b"
  image_id          = data.openstack_images_image_v2.api_vm.id

  lifecycle {
    ignore_changes = [image_id]
  }
}

resource "openstack_compute_instance_v2" "api_vm" {
  name              = "tickets-staging-api2"
  flavor_id         = data.openstack_compute_flavor_v2.api_vm.id
  availability_zone = "ru-3b"
  key_pair          = openstack_compute_keypair_v2.api_vm.name

  block_device {
    uuid                  = openstack_blockstorage_volume_v3.api_vm_boot.id
    source_type           = "volume"
    destination_type      = "volume"
    boot_index            = 0
    delete_on_termination = false
  }

  network {
    port = selectel_vpc_public_port_v1.api_vm.id
    uuid = selectel_vpc_public_port_v1.api_vm.network_id
    name = "network"
  }

  network {
    port = openstack_networking_port_v2.api_vm_private.id
  }

  lifecycle {
    # Nova omits the Selectel direct public port on read, producing false replacement.
    # Both ports are managed as separate resources; changing VM attachments needs
    # an explicit migration rather than an automatic instance replacement.
    ignore_changes = [network]

    precondition {
      condition     = data.openstack_compute_flavor_v2.api_vm.vcpus == 1 && data.openstack_compute_flavor_v2.api_vm.ram == 1024
      error_message = "The selected flavor must have 1 vCPU and 1024 MB RAM."
    }
  }
}

output "api_vm_public_ip" {
  value = selectel_vpc_public_port_v1.api_vm.ip_address
}

output "api_vm_private_ip" {
  value = one(openstack_networking_port_v2.api_vm_private.all_fixed_ips)
}

output "api_vm_inventory" {
  description = "Inventory for the API-only VM, separate from the main staging group"
  value = yamlencode({
    staging_api = {
      hosts = {
        tickets-staging-api2 = {
          ansible_host            = one(openstack_networking_port_v2.api_vm_private.all_fixed_ips)
          ansible_user            = "root"
          ansible_ssh_common_args = "-o ProxyJump=root@178.72.184.147"
          tickets_private_network = {
            interface        = "eth1"
            macaddress       = openstack_networking_port_v2.api_vm_private.mac_address
            expected_address = "10.30.0.20"
          }
        }
      }
    }
  })
}

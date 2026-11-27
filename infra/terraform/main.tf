output "staging_host_name" {
  value = "tickets-test"
}

data "openstack_networking_secgroup_v2" "staging" {
  name = "default"
}

output "lab_private_ip" {
  description = "Private IPv4 address allocated to the lab VM port"
  value       = one(openstack_networking_port_v2.lab_vm.all_fixed_ips)
}

output "ansible_inventory" {
  description = "Ansible inventory for the Terraform lab VM"

  value = yamlencode({
    terraform_lab = {
      hosts = {
        (openstack_compute_instance_v2.lab.name) = {
          ansible_host = openstack_networking_floatingip_v2.lab.address
          ansible_user = "root"
        }
      }
    }
  })
}
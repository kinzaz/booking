data "openstack_images_image_v2" "ubuntu" {
  name        = "Ubuntu 24.04 LTS 64-bit"
  visibility  = "public"
  most_recent = true
}

resource "openstack_blockstorage_volume_v3" "lab_boot" {
  name              = "tickets-lab-boot"
  size              = 20
  volume_type       = "basic.ru-3b"
  availability_zone = "ru-3b"
  image_id          = data.openstack_images_image_v2.ubuntu.id

  lifecycle {
    ignore_changes = [image_id]
  }
}

resource "openstack_compute_instance_v2" "lab" {
  name              = "tickets-lab-vm"
  flavor_id         = "9013"
  availability_zone = "ru-3b"
  key_pair          = openstack_compute_keypair_v2.lab.name

  block_device {
    uuid                  = openstack_blockstorage_volume_v3.lab_boot.id
    source_type           = "volume"
    destination_type      = "volume"
    boot_index            = 0
    delete_on_termination = false
  }

  network {
    port = openstack_networking_port_v2.lab_vm.id
  }
}
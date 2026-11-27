resource "openstack_compute_keypair_v2" "lab" {
  name       = "tickets-lab-ssh"
  public_key = file(pathexpand("~/.ssh/id_ed25519.pub"))
}

# Create this only after installing the OS from the netboot environment.
resource "ffxf_vm_eject_iso" "example" {
  vm_id   = 123
  trigger = "installation-complete"
}

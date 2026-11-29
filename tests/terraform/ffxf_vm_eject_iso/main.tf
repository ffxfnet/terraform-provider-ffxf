terraform {
  required_providers {
    ffxf = {
      source = "ffxfnet/ffxf"
    }
  }
}

variable "trigger" {
  type    = string
  default = "installation-complete"
}

resource "ffxf_vm_eject_iso" "test" {
  vm_id   = 123
  trigger = var.trigger
}

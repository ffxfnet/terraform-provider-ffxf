terraform {
  required_providers {
    ffxf = {
      source = "ffxfnet/ffxf"
    }
  }
}

data "ffxf_firewalls" "test" {}

resource "ffxf_firewall" "test" {
  name            = "web"
  private_network = true
  rules = [
    {
      direction    = "in"
      action       = "deny"
      enabled      = false
      protocol     = "tcp"
      ports        = "22"
      sources      = ["203.0.113.0/24"]
      destinations = null
      description  = "blocked ssh"
    },
    {
      direction    = "out"
      action       = "allow"
      enabled      = true
      protocol     = "udp"
      ports        = "53"
      sources      = null
      destinations = ["192.0.2.0/24"]
      description  = "dns"
    }
  ]
}

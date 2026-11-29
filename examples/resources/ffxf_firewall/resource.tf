resource "ffxf_firewall" "web" {
  name            = "web"
  private_network = true

  # Rules are evaluated in order; the first matching enabled rule wins.
  rules = [
    {
      protocol = "tcp"
      ports    = "22"
      sources  = ["203.0.113.99/32"]
      action   = "deny"
      enabled  = true
    },
    {
      protocol = "tcp"
      ports    = "22"
      sources  = ["203.0.113.0/24"]
    },
    {
      protocol = "tcp"
      ports    = "80,443"
    },
    {
      protocol = "icmp"
    },
  ]
}

resource "ffxf_firewall_member" "web" {
  firewall_id = ffxf_firewall.web.id
  vm_id       = ffxf_instance.web.id
}
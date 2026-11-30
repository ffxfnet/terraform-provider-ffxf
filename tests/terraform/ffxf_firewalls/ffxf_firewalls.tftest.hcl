mock_provider "ffxf" {
  mock_data "ffxf_firewalls" {
    defaults = {
      quota = 10
      firewalls = [{
        id              = 1
        name            = "web"
        private_network = true
        created_at      = "2026-01-01T00:00:00Z"
        rules = [
          {
            direction    = "in"
            action       = "deny"
            enabled      = false
            protocol     = "tcp"
            ports        = "22"
            sources      = ["203.0.113.0/24"]
            destinations = []
            description  = "blocked ssh"
          },
          {
            direction    = "out"
            action       = "allow"
            enabled      = true
            protocol     = "udp"
            ports        = "53"
            sources      = []
            destinations = ["192.0.2.0/24"]
            description  = "dns"
          },
        ]
      }]
    }
  }

  mock_resource "ffxf_firewall" {
    defaults = {
      id         = 1
      created_at = "2026-01-01T00:00:00Z"
      members = [{
        vm       = 7
        hostname = "web-01"
        status   = "applied"
      }]
    }
  }
}

run "firewall_fields" {
  command = apply

  assert {
    condition = (
      data.ffxf_firewalls.test.quota == 10 &&
      data.ffxf_firewalls.test.firewalls[0].private_network &&
      data.ffxf_firewalls.test.firewalls[0].rules[0].action == "deny" &&
      !data.ffxf_firewalls.test.firewalls[0].rules[0].enabled &&
      data.ffxf_firewalls.test.firewalls[0].rules[1].direction == "out" &&
      data.ffxf_firewalls.test.firewalls[0].rules[1].destinations[0] == "192.0.2.0/24"
    )
    error_message = "The firewall inventory must preserve its scope and ordered rules."
  }

  assert {
    condition = (
      ffxf_firewall.test.private_network &&
      ffxf_firewall.test.rules[0].action == "deny" &&
      !ffxf_firewall.test.rules[0].enabled &&
      ffxf_firewall.test.rules[1].action == "allow" &&
      ffxf_firewall.test.members[0].vm == 7
    )
    error_message = "The firewall resource must preserve its configured scope and rules."
  }
}

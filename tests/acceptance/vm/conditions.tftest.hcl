mock_provider "ffxf" {
  mock_resource "ffxf_instance" {
    defaults = { id = 101, ipv4 = "192.0.2.10" }
  }
  mock_resource "ffxf_vpc" {
    defaults = { id = 102 }
  }
  mock_resource "ffxf_firewall" {
    defaults = { id = 103 }
  }
  mock_resource "ffxf_ssh_key" {
    defaults = { fingerprint = "test-fingerprint" }
  }
  mock_data "ffxf_plan" {
    defaults = {
      disk_gb    = 10
      extra_disk = [{ gb = 10, prices = [] }]
    }
  }
  mock_data "ffxf_plans" {
    defaults = {
      plans = [{
        slug        = "nano"
        name        = "Nano"
        description = "Small plan"
        vcpu        = 1
        memory_mb   = 1024
        disk_gb     = 10
        traffic_tb  = null
        port_mbps   = 1000
        regions     = ["montreal"]
        status      = "available"
        prices      = []
        extra_disk  = []
      }]
    }
  }
  mock_data "ffxf_images" {
    defaults = {
      images = [{
        slug              = "debian-13"
        name              = "Debian 13"
        family            = "debian"
        category          = "linux"
        version           = "13"
        status            = "available"
        regions           = ["montreal"]
        min_disk_gb       = 10
        min_memory_mb     = 512
        default_user      = "debian"
        supports_ssh_keys = true
      }]
    }
  }
  mock_data "ffxf_vm_network" {
    defaults = {
      ipv6_prefix = "2001:db8::/64"
      private = [{
        vpc = 102, name = "test", address = "10.77.0.10", prefix_length = 24, configuration = "static"
      }]
    }
  }
  mock_data "ffxf_vms" {
    defaults = {
      vms = [{
        id      = 101, hostname = "gha-test-1", status = "running", plan = "nano", region = "montreal",
        image   = "debian-13", ipv4 = "192.0.2.10", ipv6 = null, billing_mode = "hourly",
        disk_gb = 10, extra_disk_gb = 0, disk_resize = null
      }]
    }
  }
  mock_data "ffxf_vpcs" {
    defaults = {
      vpcs = [{
        id     = 102, name = "gha-test-1", cidr = "10.77.0.0/24", region = "montreal",
        status = "active", gateway = "10.77.0.1", internet_gateway = false, members = [], created_at = "2026-01-01"
      }]
    }
  }
  mock_data "ffxf_ssh_keys" {
    defaults = {
      ssh_keys = [{
        id         = 104, name = "gha-test-1", fingerprint = "test-fingerprint",
        public_key = "test", created_at = "2026-01-01"
      }]
    }
  }
  mock_data "ffxf_firewalls" {
    defaults = {
      firewalls = [{
        id = 103, name = "gha-test-1", private_network = true, created_at = "2026-01-01"
        rules = [
          {
            direction = "in", action = "allow", enabled = true, protocol = "tcp", ports = "22",
            sources   = ["0.0.0.0/0"], destinations = null, description = "Acceptance SSH"
          },
          {
            direction = "out", action = "allow", enabled = false, protocol = "udp", ports = "53",
            sources   = null, destinations = ["192.0.2.0/24"], description = "Disabled acceptance rule"
          }
        ]
      }]
    }
  }
}

variables {
  run_id      = "test"
  run_attempt = "1"
}

run "default_configuration" {
  command = plan
}

run "supported_opt_ins" {
  command = plan

  variables {
    acceptance_extra_disk_gb = 10
    acceptance_eject_iso     = true
  }

  assert {
    condition     = length(ffxf_vm_eject_iso.acceptance) == 1 && ffxf_instance.acceptance.extra_disk_gb == 10
    error_message = "The supported extra disk and ISO-eject opt-ins were not planned."
  }
}

run "reject_unsupported_disk" {
  command = plan

  variables {
    acceptance_extra_disk_gb = 20
  }

  expect_failures = [ffxf_instance.acceptance]
}

run "reject_missing_plan" {
  command = plan

  override_data {
    target = data.ffxf_plans.catalog
    values = { plans = [] }
  }

  expect_failures = [data.ffxf_plans.catalog]
}

run "reject_missing_image" {
  command = plan

  override_data {
    target = data.ffxf_images.catalog
    values = { images = [] }
  }

  expect_failures = [data.ffxf_images.catalog]
}

run "matching_inventories" {
  command = apply
}

run "reject_missing_private_network" {
  command = plan

  override_data {
    target = data.ffxf_vm_network.acceptance
    values = { ipv6_prefix = "2001:db8::/64", private = [] }
  }

  expect_failures = [data.ffxf_vm_network.acceptance]
}

run "reject_missing_vm" {
  command = plan

  override_data {
    target = data.ffxf_vms.all
    values = { vms = [] }
  }

  expect_failures = [data.ffxf_vms.all]
}

run "reject_missing_vpc" {
  command = plan

  override_data {
    target = data.ffxf_vpcs.all
    values = { vpcs = [] }
  }

  expect_failures = [data.ffxf_vpcs.all]
}

run "reject_missing_firewall" {
  command = plan

  override_data {
    target = data.ffxf_firewalls.all
    values = { firewalls = [] }
  }

  expect_failures = [data.ffxf_firewalls.all]
}

run "reject_firewall_field_mismatch" {
  command = plan

  override_data {
    target = data.ffxf_firewalls.all
    values = {
      firewalls = [{
        id = 103, name = "gha-test-1", private_network = false, created_at = "2026-01-01", rules = []
      }]
    }
  }

  expect_failures = [data.ffxf_firewalls.all]
}

run "reject_missing_ssh_key" {
  command = plan

  override_data {
    target = data.ffxf_ssh_keys.all
    values = { ssh_keys = [] }
  }

  expect_failures = [data.ffxf_ssh_keys.all]
}

run "grow_disk_in_place" {
  command = apply

  variables {
    acceptance_extra_disk_gb = 10
  }

  override_data {
    target = data.ffxf_vms.all
    values = {
      vms = [{
        id      = 101, hostname = "gha-test-1", status = "running", plan = "nano", region = "montreal",
        image   = "debian-13", ipv4 = "192.0.2.10", ipv6 = null, billing_mode = "hourly",
        disk_gb = 20, extra_disk_gb = 10, disk_resize = "restart_to_use"
      }]
    }
  }

  assert {
    condition     = ffxf_instance.acceptance.id == 101 && ffxf_instance.acceptance.extra_disk_gb == 10
    error_message = "The mock disk growth did not retain the VM ID and requested disk size."
  }
}

run "reject_incorrect_grown_disk" {
  command = plan

  variables {
    acceptance_extra_disk_gb = 10
  }

  override_data {
    target = data.ffxf_vms.all
    values = {
      vms = [{
        id      = 101, hostname = "gha-test-1", status = "running", plan = "nano", region = "montreal",
        image   = "debian-13", ipv4 = "192.0.2.10", ipv6 = null, billing_mode = "hourly",
        disk_gb = 10, extra_disk_gb = 10, disk_resize = "resizing"
      }]
    }
  }

  expect_failures = [data.ffxf_vms.all]
}

run "reject_unknown_resize_status" {
  command = plan

  variables {
    acceptance_extra_disk_gb = 10
  }

  override_data {
    target = data.ffxf_vms.all
    values = {
      vms = [{
        id      = 101, hostname = "gha-test-1", status = "running", plan = "nano", region = "montreal",
        image   = "debian-13", ipv4 = "192.0.2.10", ipv6 = null, billing_mode = "hourly",
        disk_gb = 20, extra_disk_gb = 10, disk_resize = "unexpected"
      }]
    }
  }

  expect_failures = [data.ffxf_vms.all]
}

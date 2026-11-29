mock_provider "ffxf" {
  mock_resource "ffxf_instance" {
    defaults = { id = 123, ipv4 = "192.0.2.1" }
  }
}

run "instance-ssh-keys" {
  command = apply
  assert {
    condition     = toset(ffxf_instance.test.ssh_keys) == toset(["SHA256:key"])
    error_message = "expected SSH keys in config"
  }
  assert {
    condition     = ffxf_instance.test.vpc == 10 && ffxf_instance.test.vpc_ip == "10.0.0.15" && ffxf_instance.test.extra_disk_gb == 20
    error_message = "expected creation-time VPC settings and extra disk size in config"
  }
}

run "invalid-destroy-when" {
  command = plan
  variables { destroy_when = "later" }
  expect_failures = [var.destroy_when]
}

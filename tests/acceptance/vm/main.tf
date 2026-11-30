terraform {
  required_providers {
    ffxf = {
      source = "ffxfnet/ffxf"
    }
  }
}

provider "ffxf" {}

variable "run_id" {
  type = string
}

variable "run_attempt" {
  type = string
}

variable "acceptance_extra_disk_gb" {
  type        = number
  default     = null
  description = "Paid extra disk target in GB for a second apply after creating the VM without extra disk. Select a size supported by the plan."

  validation {
    condition     = var.acceptance_extra_disk_gb == null ? true : (var.acceptance_extra_disk_gb > 0 && var.acceptance_extra_disk_gb == floor(var.acceptance_extra_disk_gb))
    error_message = "acceptance_extra_disk_gb must be null or a positive whole number."
  }
}

variable "acceptance_eject_iso" {
  type        = bool
  default     = false
  description = "Set true only when installation is complete and the VM's netboot.xyz ISO should be ejected."
}

data "ffxf_plan" "test" {
  slug = "nano"
}

data "ffxf_region" "test" {
  slug = "montreal"
}

data "ffxf_image" "test" {
  slug = "debian-13"
}

locals {
  name = "gha-${var.run_id}-${var.run_attempt}"
}

# Throwaway public key; its private half was never kept. Destroying it removes the key from the account.
resource "ffxf_ssh_key" "acceptance" {
  name       = local.name
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK5qIyZWuJL9XZISbOW9e1D6+/dXw+U8ZLUW9asIhjT8 ffxf-acceptance"
}

resource "ffxf_vpc" "acceptance" {
  name   = local.name
  cidr   = "10.77.0.0/24"
  region = data.ffxf_region.test.slug
}

resource "ffxf_firewall" "acceptance" {
  name            = local.name
  private_network = true

  rules = [
    {
      direction   = "in"
      action      = "allow"
      enabled     = true
      protocol    = "tcp"
      ports       = "22"
      sources     = ["0.0.0.0/0"]
      description = "Acceptance SSH"
    },
    {
      direction   = "in"
      action      = "allow"
      enabled     = true
      protocol    = "icmp"
      description = "Acceptance ping"
    },
    {
      direction    = "out"
      action       = "allow"
      enabled      = false
      protocol     = "udp"
      ports        = "53"
      destinations = ["192.0.2.0/24"]
      description  = "Disabled acceptance rule"
    },
  ]
}

resource "ffxf_instance" "acceptance" {
  hostname = local.name
  plan     = data.ffxf_plan.test.slug
  region   = data.ffxf_region.test.slug
  image    = data.ffxf_image.test.slug
  billing  = "hourly"
  ssh_keys = [ffxf_ssh_key.acceptance.fingerprint]
  vpc      = ffxf_vpc.acceptance.id
  vpc_ip   = "10.77.0.10"

  extra_disk_gb = var.acceptance_extra_disk_gb

  lifecycle {
    precondition {
      condition = var.acceptance_extra_disk_gb == null ? true : contains(
        [for option in data.ffxf_plan.test.extra_disk : option.gb], var.acceptance_extra_disk_gb
      )
      error_message = "acceptance_extra_disk_gb must match an extra-disk option offered by the selected plan."
    }
  }
}

resource "ffxf_firewall_member" "acceptance" {
  firewall_id = ffxf_firewall.acceptance.id
  vm_id       = ffxf_instance.acceptance.id
}

resource "ffxf_vm_power_state" "acceptance" {
  vm_id  = ffxf_instance.acceptance.id
  state  = "running"
  method = "graceful"
}

resource "ffxf_vm_eject_iso" "acceptance" {
  count   = var.acceptance_eject_iso ? 1 : 0
  vm_id   = ffxf_instance.acceptance.id
  trigger = "acceptance-${var.run_id}-${var.run_attempt}"

  depends_on = [ffxf_vm_power_state.acceptance]
}

data "ffxf_vm_network" "acceptance" {
  vm_id = ffxf_instance.acceptance.id

  lifecycle {
    postcondition {
      condition = length([
        for network in self.private : network
        if network.vpc == ffxf_vpc.acceptance.id && network.address == "10.77.0.10"
      ]) == 1
      error_message = "The VM was not created with its requested VPC and private IP address."
    }
  }
}

resource "ffxf_vm_ipv6_address" "acceptance" {
  vm_id   = ffxf_instance.acceptance.id
  address = cidrhost(strcontains(data.ffxf_vm_network.acceptance.ipv6_prefix, "/") ? data.ffxf_vm_network.acceptance.ipv6_prefix : "${data.ffxf_vm_network.acceptance.ipv6_prefix}/64", 66)

  lifecycle {
    ignore_changes = [address]
  }
}

# ffxf_vm_rdns is not exercised: the API only accepts a hostname that already resolves to the address,
# which needs a DNS record the workflow does not own.

# Read-only lookups: these fail the run if the API shape drifts from the provider models.
data "ffxf_plans" "catalog" {
  region = data.ffxf_region.test.slug

  lifecycle {
    postcondition {
      condition     = contains([for plan in self.plans : plan.slug], data.ffxf_plan.test.slug)
      error_message = "The selected VM plan is missing from the filtered catalog."
    }
  }
}

data "ffxf_images" "catalog" {
  region   = data.ffxf_region.test.slug
  plan     = data.ffxf_plan.test.slug
  category = "linux"

  lifecycle {
    postcondition {
      condition     = contains([for image in self.images : image.slug], data.ffxf_image.test.slug)
      error_message = "The selected VM image is missing from the filtered catalog."
    }
  }
}

data "ffxf_vpcs" "all" {
  depends_on = [ffxf_vpc.acceptance]

  lifecycle {
    postcondition {
      condition = length([
        for vpc in self.vpcs : vpc
        if vpc.id == ffxf_vpc.acceptance.id && vpc.cidr == ffxf_vpc.acceptance.cidr
      ]) == 1
      error_message = "The acceptance VPC or its CIDR is missing from the inventory."
    }
  }
}

data "ffxf_firewalls" "all" {
  depends_on = [ffxf_firewall.acceptance]

  lifecycle {
    postcondition {
      condition = length([
        for firewall in self.firewalls : firewall
        if firewall.id == ffxf_firewall.acceptance.id &&
        firewall.private_network == true &&
        length([
          for rule in firewall.rules : rule
          if rule.direction == "in" &&
          rule.action == "allow" &&
          rule.enabled == true &&
          rule.protocol == "tcp" &&
          rule.ports == "22" &&
          try(length(rule.sources) == 1 && contains(rule.sources, "0.0.0.0/0"), false) &&
          rule.description == "Acceptance SSH"
        ]) == 1 &&
        length([
          for rule in firewall.rules : rule
          if rule.direction == "out" &&
          rule.action == "allow" &&
          rule.enabled == false &&
          rule.protocol == "udp" &&
          rule.ports == "53" &&
          try(length(rule.destinations) == 1 && contains(rule.destinations, "192.0.2.0/24"), false) &&
          rule.description == "Disabled acceptance rule"
        ]) == 1
      ]) == 1
      error_message = "The firewall inventory does not include the configured firewall fields and rules."
    }
  }
}

data "ffxf_ssh_keys" "all" {
  depends_on = [ffxf_ssh_key.acceptance]

  lifecycle {
    postcondition {
      condition = length([
        for ssh_key in self.ssh_keys : ssh_key
        if ssh_key.fingerprint == ffxf_ssh_key.acceptance.fingerprint
      ]) == 1
      error_message = "The acceptance SSH key is missing from the inventory."
    }
  }
}

data "ffxf_vms" "all" {
  depends_on = [ffxf_instance.acceptance]

  lifecycle {
    postcondition {
      condition = (
        ffxf_instance.acceptance.ipv4 != null &&
        length([
          for vm in self.vms : vm
          if vm.id == ffxf_instance.acceptance.id &&
          vm.hostname == ffxf_instance.acceptance.hostname &&
          vm.plan == data.ffxf_plan.test.slug &&
          vm.image == data.ffxf_image.test.slug &&
          vm.extra_disk_gb == coalesce(var.acceptance_extra_disk_gb, 0) &&
          vm.disk_gb >= data.ffxf_plan.test.disk_gb + coalesce(var.acceptance_extra_disk_gb, 0) &&
          (vm.disk_resize == null || contains(["resizing", "restart_to_use"], vm.disk_resize))
        ]) == 1
      )
      error_message = "The acceptance instance or its disk size, extra disk, or resize status does not match the VM inventory."
    }
  }
}

data "ffxf_vm_metrics" "acceptance" {
  vm_id     = ffxf_instance.acceptance.id
  timeframe = "hour"
}

data "ffxf_vm_backups" "acceptance" {
  vm_id = ffxf_instance.acceptance.id
}

data "ffxf_vm_actions" "acceptance" {
  vm_id = ffxf_instance.acceptance.id

  depends_on = [ffxf_vm_power_state.acceptance]
}

output "acceptance_vm_id" {
  value = ffxf_instance.acceptance.id
}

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

variable "billing_mode" {
  type        = string
  description = "Load-balancer creation billing period. Use monthly or yearly only when explicitly opting into that paid period."
  default     = "hourly"

  validation {
    condition     = contains(["hourly", "monthly", "yearly"], var.billing_mode)
    error_message = "billing_mode must be hourly, monthly, or yearly."
  }
}

variable "coupon" {
  type        = string
  description = "Optional valid promo code for an explicitly selected monthly or yearly billing period."
  default     = ""
  sensitive   = true
}

variable "source_https_pool_test_config" {
  description = "Pool configuration for offline negative tests; leave the defaults for live acceptance runs."
  type = object({
    protocol    = optional(string, "tcp")
    algorithm   = optional(string, "source")
    health_type = optional(string, "https")
    health_path = optional(string, "/health")
    target_port = optional(number, 8080)
  })
  default = {}
}

data "ffxf_region" "test" {
  slug = "montreal"
}

data "ffxf_plan" "test" {
  slug = "nano"
}

data "ffxf_image" "test" {
  slug = "debian-13"
}

locals {
  name = "gha-${var.run_id}-${var.run_attempt}"
}

resource "ffxf_vpc" "acceptance" {
  name   = local.name
  cidr   = "10.79.0.0/24"
  region = data.ffxf_region.test.slug
}

resource "ffxf_load_balancer" "acceptance" {
  name         = local.name
  vpc          = ffxf_vpc.acceptance.id
  billing_mode = var.billing_mode
  coupon       = var.coupon != "" ? var.coupon : null

  lifecycle {
    precondition {
      condition     = var.coupon == "" || contains(["monthly", "yearly"], var.billing_mode)
      error_message = "A coupon can only be used with monthly or yearly billing_mode."
    }

    postcondition {
      condition = (
        try(self.billing.mode, "") == var.billing_mode ||
        try(self.billing.pending_invoice.mode, "") == var.billing_mode
      )
      error_message = "The load balancer does not report the requested active or pending billing mode."
    }
  }
}

# A backend VM must belong to the load balancer's VPC before it can be a pool target.
resource "ffxf_instance" "acceptance" {
  hostname = local.name
  plan     = data.ffxf_plan.test.slug
  region   = data.ffxf_region.test.slug
  image    = data.ffxf_image.test.slug
  billing  = "hourly"
}

resource "ffxf_vpc_member" "acceptance" {
  vpc_id = ffxf_vpc.acceptance.id
  vm_id  = ffxf_instance.acceptance.id
}

resource "ffxf_load_balancer_pool" "acceptance" {
  load_balancer_id = ffxf_load_balancer.acceptance.id
  name             = "acceptance"
  protocol         = "http"
  algorithm        = "roundrobin"
  health_type      = "tcp"

  targets = [
    {
      vm   = ffxf_vpc_member.acceptance.vm_id
      port = 8080
    },
  ]
}

resource "ffxf_load_balancer_pool" "source_https" {
  load_balancer_id = ffxf_load_balancer.acceptance.id
  name             = "source-https"
  protocol         = var.source_https_pool_test_config.protocol
  algorithm        = var.source_https_pool_test_config.algorithm
  health_type      = var.source_https_pool_test_config.health_type
  health_path      = var.source_https_pool_test_config.health_path

  targets = [
    {
      vm   = ffxf_vpc_member.acceptance.vm_id
      port = var.source_https_pool_test_config.target_port
    },
  ]

  lifecycle {
    postcondition {
      condition = (
        self.protocol == "tcp" &&
        self.algorithm == "source" &&
        self.health_type == "https" &&
        self.health_path == "/health" &&
        try(length(self.targets) == 1 && self.targets[0].vm != null && self.targets[0].port == 8080, false)
      )
      error_message = "The source-IP pool did not retain its TCP HTTPS health-check configuration and target."
    }
  }
}

resource "ffxf_load_balancer_listener" "acceptance" {
  load_balancer_id = ffxf_load_balancer.acceptance.id
  port             = 80
  protocol         = "http"
  default_pool     = ffxf_load_balancer_pool.acceptance.id
}

check "pool_has_target" {
  assert {
    condition     = length(ffxf_load_balancer_pool.acceptance.targets) == 1 && ffxf_load_balancer_pool.acceptance.targets[0].address != ""
    error_message = "The VM was not attached to the pool as a target."
  }
}

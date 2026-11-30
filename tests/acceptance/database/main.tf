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
  description = "Database creation billing period. Use monthly or yearly only when explicitly opting into that paid period."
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

data "ffxf_region" "test" {
  slug = "montreal"
}

locals {
  name = "gha-${var.run_id}-${var.run_attempt}"
}

resource "ffxf_vpc" "acceptance" {
  name   = local.name
  cidr   = "10.78.0.0/24"
  region = data.ffxf_region.test.slug
}

data "ffxf_database_options" "catalog" {}

resource "ffxf_database" "acceptance" {
  name    = local.name
  vpc     = ffxf_vpc.acceptance.id
  engine  = "postgresql"
  billing = var.billing_mode
  coupon  = var.coupon != "" ? var.coupon : null

  lifecycle {
    precondition {
      condition     = var.coupon == "" || contains(["monthly", "yearly"], var.billing_mode)
      error_message = "A coupon can only be used with monthly or yearly billing_mode."
    }

    postcondition {
      condition = (
        try(jsondecode(self.database_json).billing.mode, "") == var.billing_mode ||
        try(jsondecode(self.database_json).billing.pending_invoice.mode, "") == var.billing_mode
      )
      error_message = "The database does not report the requested active or pending billing mode in its API response."
    }
  }
}

resource "ffxf_database_user" "acceptance" {
  database_id = ffxf_database.acceptance.id
  username    = "acceptance"
}

resource "ffxf_database_logical_database" "acceptance" {
  database_id = ffxf_database.acceptance.id
  name        = "acceptance"
}

data "ffxf_database_credentials" "acceptance" {
  database_id = ffxf_database.acceptance.id

  depends_on = [ffxf_database_user.acceptance]
}

data "ffxf_databases" "all" {
  depends_on = [ffxf_database.acceptance]
}

# A fork is a second billed database that takes several minutes to provision.
resource "ffxf_database_fork" "acceptance" {
  source_database_id = ffxf_database.acceptance.id
  name               = "${local.name}-fork"
}

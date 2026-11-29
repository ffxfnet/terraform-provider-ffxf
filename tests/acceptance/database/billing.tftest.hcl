mock_provider "ffxf" {}

variables {
  run_id      = "mock"
  run_attempt = "1"
}

run "hourly_active" {
  command = plan

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "{\"billing\":{\"mode\":\"hourly\"}}" }
  }
  assert {
    condition     = jsondecode(ffxf_database.acceptance.database_json).billing.mode == "hourly"
    error_message = "The hourly billing response was not reflected in the mock."
  }
}

run "monthly_active" {
  command = plan
  variables {
    billing_mode = "monthly"
    coupon       = "test-coupon"
  }

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "{\"billing\":{\"mode\":\"monthly\"}}" }
  }
  assert {
    condition     = jsondecode(ffxf_database.acceptance.database_json).billing.mode == "monthly" && ffxf_database.acceptance.coupon == "test-coupon"
    error_message = "The active monthly billing and coupon inputs were not reflected in the mock."
  }
}

run "yearly_pending" {
  command = plan
  variables {
    billing_mode = "yearly"
  }

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "{\"billing\":{\"mode\":\"hourly\",\"pending_invoice\":{\"mode\":\"yearly\"}}}" }
  }
  assert {
    condition     = jsondecode(ffxf_database.acceptance.database_json).billing.pending_invoice.mode == "yearly"
    error_message = "The yearly pending invoice was not reflected in the mock."
  }
}

run "period_not_ordered" {
  command = plan
  variables {
    billing_mode = "monthly"
  }

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "{\"billing\":{\"mode\":\"hourly\"}}" }
  }
  expect_failures = [ffxf_database.acceptance]
}

run "missing_billing" {
  command = plan

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "{}" }
  }
  expect_failures = [ffxf_database.acceptance]
}

run "malformed_billing_response" {
  command = plan

  override_resource {
    target = ffxf_database.acceptance
    values = { database_json = "not-json" }
  }
  expect_failures = [ffxf_database.acceptance]
}

run "reject_hourly_coupon" {
  command = plan
  variables {
    coupon = "test-coupon"
  }
  expect_failures = [ffxf_database.acceptance]
}

run "reject_invalid_billing_mode" {
  command = plan
  variables {
    billing_mode = "weekly"
  }
  expect_failures = [var.billing_mode]
}

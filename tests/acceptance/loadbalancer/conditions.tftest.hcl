mock_provider "ffxf" {
  mock_resource "ffxf_load_balancer" {
    defaults = {
      billing = { mode = "hourly", currency = "CAD", rate = null, price = null, renews_at = null, pending_invoice = null }
    }
  }
}

variables {
  run_id      = "mock"
  run_attempt = "1"
}

run "hourly_and_source_https" {
  command = apply

  assert {
    condition     = length(ffxf_load_balancer_pool.source_https.targets) == 1 && ffxf_load_balancer_pool.source_https.targets[0].vm != null && ffxf_load_balancer_pool.source_https.targets[0].port == 8080
    error_message = "The mock must return the pool target so the postcondition is evaluated."
  }
}

run "reject_wrong_algorithm" {
  command = plan
  variables {
    source_https_pool_test_config = { algorithm = "roundrobin" }
  }
  expect_failures = [ffxf_load_balancer_pool.source_https]
}

run "reject_wrong_health_type" {
  command = plan
  variables {
    source_https_pool_test_config = { health_type = "tcp" }
  }
  expect_failures = [ffxf_load_balancer_pool.source_https]
}

run "reject_wrong_protocol" {
  command = plan
  variables {
    source_https_pool_test_config = { protocol = "http" }
  }
  expect_failures = [ffxf_load_balancer_pool.source_https]
}

run "reject_wrong_health_path" {
  command = plan
  variables {
    source_https_pool_test_config = { health_path = "/wrong" }
  }
  expect_failures = [ffxf_load_balancer_pool.source_https]
}

run "reject_wrong_target_port" {
  command = plan
  variables {
    source_https_pool_test_config = { target_port = 8081 }
  }
  expect_failures = [ffxf_load_balancer_pool.source_https]
}

run "monthly_active" {
  command = plan
  variables {
    billing_mode = "monthly"
    coupon       = "test-coupon"
  }
  override_resource {
    target = ffxf_load_balancer.acceptance
    values = { billing = { mode = "monthly", currency = "CAD", rate = null, price = null, renews_at = null, pending_invoice = null } }
  }
  assert {
    condition     = ffxf_load_balancer.acceptance.billing.mode == "monthly" && ffxf_load_balancer.acceptance.coupon == "test-coupon"
    error_message = "The active monthly billing and coupon inputs were not reflected in the mock."
  }
}

run "yearly_pending" {
  command = plan
  variables {
    billing_mode = "yearly"
  }
  override_resource {
    target = ffxf_load_balancer.acceptance
    values = {
      billing = { mode = "hourly", currency = "CAD", rate = null, price = null, renews_at = null, pending_invoice = { id = 1, mode = "yearly", url = "https://example.invalid/invoice" } }
    }
  }
  assert {
    condition     = ffxf_load_balancer.acceptance.billing.pending_invoice.mode == "yearly"
    error_message = "The yearly pending invoice was not reflected in the mock."
  }
}

run "period_not_ordered" {
  command = plan
  variables {
    billing_mode = "monthly"
  }
  override_resource {
    target = ffxf_load_balancer.acceptance
    values = { billing = { mode = "hourly", currency = "CAD", rate = null, price = null, renews_at = null, pending_invoice = null } }
  }
  expect_failures = [ffxf_load_balancer.acceptance]
}

run "missing_billing" {
  command = plan
  override_resource {
    target = ffxf_load_balancer.acceptance
    values = { billing = null }
  }
  expect_failures = [ffxf_load_balancer.acceptance]
}

run "reject_hourly_coupon" {
  command = plan
  variables {
    coupon = "test-coupon"
  }
  expect_failures = [ffxf_load_balancer.acceptance]
}

run "reject_invalid_billing_mode" {
  command = plan
  variables {
    billing_mode = "weekly"
  }
  expect_failures = [var.billing_mode]
}

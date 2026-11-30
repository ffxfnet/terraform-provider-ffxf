mock_provider "ffxf" {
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
        extra_disk = [{
          gb = 10
          prices = [{
            currency = "CAD"
            monthly  = "2.00"
            annual   = "20.00"
          }]
        }]
      }]
    }
  }

  mock_data "ffxf_plan" {
    defaults = {
      extra_disk = [{
        gb = 10
        prices = [{
          currency = "CAD"
          monthly  = "2.00"
          annual   = "20.00"
        }]
      }]
    }
  }
}

run "matching_disk_prices" {
  command         = apply
  expect_failures = [check.catalog_not_empty, check.access_lists_readable]
}

run "plan_without_extra_disks" {
  command = plan

  override_data {
    target = data.ffxf_plans.all
    values = {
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

  override_data {
    target = data.ffxf_plan.first
    values = { extra_disk = [] }
  }

  expect_failures = [check.catalog_not_empty, check.access_lists_readable]
}

run "mismatched_disk_prices" {
  command = plan

  override_data {
    target = data.ffxf_plan.first
    values = {
      extra_disk = [{
        gb     = 10
        prices = [{ currency = "CAD", monthly = "3.00", annual = "20.00" }]
      }]
    }
  }

  expect_failures = [data.ffxf_plan.first, check.catalog_not_empty, check.access_lists_readable]
}

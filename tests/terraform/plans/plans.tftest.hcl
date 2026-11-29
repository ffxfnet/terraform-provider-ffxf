mock_provider "ffxf" {
  mock_data "ffxf_plans" {
    defaults = {
      plans = [
        {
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
          extra_disk = [
            {
              gb = 10
              prices = [
                { currency = "CAD", monthly = "2.00", annual = "20.00" },
                { currency = "USD", monthly = "1.50", annual = null },
              ]
            },
            { gb = 20, prices = [] },
          ]
        },
        {
          slug        = "pro"
          name        = "Pro"
          description = "Larger plan"
          vcpu        = 2
          memory_mb   = 2048
          disk_gb     = 20
          traffic_tb  = 5
          port_mbps   = 1000
          regions     = ["montreal"]
          status      = "available"
          prices      = []
          extra_disk  = []
        },
      ]
    }
  }
}

run "mock_plans" {
  command = apply
  assert {
    condition = (
      length(data.ffxf_plans.catalog.plans) == 2 &&
      data.ffxf_plans.catalog.plans[0].extra_disk[0].gb == 10 &&
      data.ffxf_plans.catalog.plans[0].extra_disk[0].prices[0].currency == "CAD" &&
      data.ffxf_plans.catalog.plans[0].extra_disk[0].prices[0].monthly == "2.00" &&
      data.ffxf_plans.catalog.plans[0].extra_disk[0].prices[0].annual == "20.00" &&
      data.ffxf_plans.catalog.plans[0].extra_disk[0].prices[1].annual == null &&
      length(data.ffxf_plans.catalog.plans[0].extra_disk[1].prices) == 0 &&
      length(data.ffxf_plans.catalog.plans[1].extra_disk) == 0
    )
    error_message = "plans should expose extra disk sizes and their prices"
  }
}

run "mock_empty_plans" {
  command = apply
  override_data {
    target = data.ffxf_plans.catalog
    values = { plans = [] }
  }
  assert {
    condition     = length(data.ffxf_plans.catalog.plans) == 0
    error_message = "plans should be empty in the mock"
  }
}

mock_provider "ffxf" {}

run "eject" {
  command = apply

  assert {
    condition     = ffxf_vm_eject_iso.test.vm_id == 123 && ffxf_vm_eject_iso.test.trigger == "installation-complete"
    error_message = "expected the configured VM and trigger"
  }
}

run "new_trigger" {
  command = apply

  variables {
    trigger = "eject-again"
  }

  assert {
    condition     = ffxf_vm_eject_iso.test.trigger == "eject-again"
    error_message = "expected the updated trigger"
  }
}

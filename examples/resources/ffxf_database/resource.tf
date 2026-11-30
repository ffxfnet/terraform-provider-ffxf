resource "ffxf_database" "example" {
  name    = "orders"
  vpc     = 123
  billing = "monthly"
  # coupon = "PROMO"
}

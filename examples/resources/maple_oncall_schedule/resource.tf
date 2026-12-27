resource "maple_oncall_schedule" "checkout" {
  name      = "Checkout"
  time_zone = "Europe/Berlin"
  layers = jsonencode([{
    name         = "Primary"
    participants = ["user_2abc…", "user_2def…"]
    rotation     = { kind = "weekly", handoff_weekday = "mon", handoff_time = "09:00" }
    starts_at    = "2027-01-04T08:00:00Z"
  }])
}

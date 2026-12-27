resource "maple_maintenance_window" "weekend_database" {
  name     = "Weekend database maintenance"
  matchers = jsonencode({ services = ["postgres"] })
  schedule = jsonencode({
    type             = "weekly"
    time_zone        = "Europe/Berlin"
    days             = ["sat"]
    start_time       = "02:00"
    duration_minutes = 90
  })
}

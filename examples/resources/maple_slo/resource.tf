resource "maple_slo" "checkout_availability" {
  name           = "Checkout availability"
  service_name   = "checkout"
  environments   = ["production"]
  sli            = jsonencode({ type = "availability" })
  target_percent = 99.9

  alerting = jsonencode({
    critical_destination_ids = [maple_alert_destination.pagerduty.id]
    warning_destination_ids  = [maple_alert_destination.team_email.id]
  })
}

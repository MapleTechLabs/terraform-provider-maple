resource "maple_alert_destination" "pagerduty" {
  type            = "pagerduty"
  name            = "Primary on-call"
  integration_key = var.pagerduty_integration_key
}

resource "maple_alert_destination" "team_email" {
  type            = "email"
  name            = "Checkout team"
  member_user_ids = ["user_2abc…"]
}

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

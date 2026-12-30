resource "maple_alert_destination" "pagerduty" {
  type            = "pagerduty"
  name            = "Primary on-call"
  integration_key = var.pagerduty_integration_key
}

resource "maple_oncall_schedule" "primary" {
  name      = "Checkout"
  time_zone = "Europe/Berlin"
  layers = jsonencode([{
    name         = "Primary"
    participants = ["user_2abc…", "user_2def…"]
    rotation     = { kind = "weekly", handoff_weekday = "mon", handoff_time = "09:00" }
    starts_at    = "2027-01-04T08:00:00Z"
  }])
}

resource "maple_escalation_chain" "checkout" {
  name = "Checkout on-call"
  steps = jsonencode([
    {
      targets      = [{ type = "schedule", schedule_id = maple_oncall_schedule.primary.id }]
      wait_minutes = 10
    },
    {
      targets      = [{ type = "destination", destination_id = maple_alert_destination.pagerduty.id }]
      wait_minutes = 15
    },
  ])
  repeat_count = 1
}

resource "maple_alert_rule" "checkout_errors" {
  name           = "Checkout error rate"
  signal_type    = "error_rate"
  comparator     = "gt"
  window_minutes = 5
  service_names  = ["checkout"]
  thresholds = jsonencode([{
    severity            = "critical"
    value               = 0.05
    destination_ids     = []
    escalation_chain_id = maple_escalation_chain.checkout.id
  }])
}

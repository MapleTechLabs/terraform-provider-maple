resource "maple_ingest_rule" "drop_debug" {
  name       = "Drop debug logs"
  signals    = ["logs"]
  conditions = jsonencode([{ field = "severity", op = "lt", value = "info" }])
  action     = jsonencode({ type = "drop", keep_percent = 0 })
}

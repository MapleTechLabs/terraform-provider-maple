resource "maple_source" "checkout_staging" {
  name                = "Checkout staging"
  platform            = "nodejs"
  allowed_signals     = ["traces", "logs"]
  resource_attributes = jsonencode([{ key = "deployment.environment", value = "staging", mode = "set" }])
}

output "checkout_ingest_token" {
  value     = maple_source.checkout_staging.secret
  sensitive = true
}

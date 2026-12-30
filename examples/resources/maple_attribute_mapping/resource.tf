resource "maple_attribute_mapping" "tenant" {
  name           = "Tenant ID"
  source_context = "span"
  source_key     = "tenant"
  target_key     = "tenant.id"
  operation      = "move"
}

resource "azurerm_application_gateway" "main" {
  waf_configuration {
    enabled = false
  }
}

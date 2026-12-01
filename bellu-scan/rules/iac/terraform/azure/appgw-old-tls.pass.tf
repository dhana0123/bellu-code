resource "azurerm_application_gateway" "main" {
  ssl_policy {
    min_protocol_version = "TLSv1_2"
  }
}

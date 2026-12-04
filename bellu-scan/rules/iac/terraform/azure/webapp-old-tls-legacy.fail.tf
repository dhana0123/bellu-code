resource "azurerm_app_service" "main" {
  site_config {
    min_tls_version = "1.0"
  }
}

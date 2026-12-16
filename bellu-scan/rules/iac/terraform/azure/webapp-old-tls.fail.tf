resource "azurerm_linux_web_app" "main" {
  site_config {
    minimum_tls_version = "1.0"
  }
}

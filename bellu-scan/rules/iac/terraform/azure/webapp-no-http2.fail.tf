resource "azurerm_linux_web_app" "main" {
  site_config {
    http2_enabled = false
  }
}

resource "azurerm_linux_web_app" "main" {
  site_config {
    remote_debugging_enabled = false
  }
}

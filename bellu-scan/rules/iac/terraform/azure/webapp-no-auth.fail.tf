resource "azurerm_linux_web_app" "main" {
  auth_settings {
    enabled = false
  }
}

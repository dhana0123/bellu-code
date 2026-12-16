resource "azurerm_linux_web_app" "main" {
  site_config {
    ftps_state = "AllAllowed"
  }
}

resource "azurerm_linux_web_app" "main" {
  identity {
    type = "SystemAssigned"
  }
}

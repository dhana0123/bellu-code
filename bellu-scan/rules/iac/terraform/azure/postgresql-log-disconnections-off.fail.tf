resource "azurerm_postgresql_configuration" "main" {
  name = "log_disconnections"
  value = "off"
}

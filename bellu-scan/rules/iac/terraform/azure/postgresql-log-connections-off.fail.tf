resource "azurerm_postgresql_configuration" "main" {
  name = "log_connections"
  value = "off"
}

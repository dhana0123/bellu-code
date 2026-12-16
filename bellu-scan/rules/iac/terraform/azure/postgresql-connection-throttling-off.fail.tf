resource "azurerm_postgresql_configuration" "main" {
  name = "connection_throttling"
  value = "off"
}

resource "azurerm_postgresql_configuration" "main" {
  name = "log_checkpoints"
  value = "off"
}

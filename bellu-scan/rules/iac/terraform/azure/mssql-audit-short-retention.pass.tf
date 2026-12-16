resource "azurerm_mssql_server_extended_auditing_policy" "main" {
  retention_in_days = 90
}

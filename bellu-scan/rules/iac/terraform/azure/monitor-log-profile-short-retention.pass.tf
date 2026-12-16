resource "azurerm_monitor_log_profile" "main" {
  retention_policy {
    days = 365
  }
}

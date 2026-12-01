resource "azurerm_network_watcher_flow_log" "main" {
  retention_policy {
    days = 30
  }
}

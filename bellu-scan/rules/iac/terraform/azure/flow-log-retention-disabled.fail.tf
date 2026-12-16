resource "azurerm_network_watcher_flow_log" "main" {
  retention_policy {
    enabled = false
  }
}

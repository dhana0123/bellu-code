resource "azurerm_kubernetes_cluster" "main" {
  oms_agent {
    log_analytics_workspace_id = "/subscriptions/x/law"
  }
}

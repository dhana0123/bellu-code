resource "azurerm_storage_account" "main" {
  network_rules {
    default_action = "Allow"
  }
}

resource "azurerm_key_vault" "main" {
  network_acls {
    default_action = "Deny"
    bypass = "AzureServices"
  }
}

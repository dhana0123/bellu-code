resource "azurerm_role_definition" "main" {
  permissions {
    actions = ["Microsoft.Storage/storageAccounts/read"]
  }
}

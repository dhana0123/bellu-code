resource "azurerm_cosmosdb_account" "main" {
  key_vault_key_id = "https://v.vault.azure.net/keys/k"
}

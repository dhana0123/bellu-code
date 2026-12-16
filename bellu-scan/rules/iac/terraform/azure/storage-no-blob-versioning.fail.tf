resource "azurerm_storage_account" "main" {
  blob_properties {
    versioning_enabled = false
  }
}

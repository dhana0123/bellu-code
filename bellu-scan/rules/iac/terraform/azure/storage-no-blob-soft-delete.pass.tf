resource "azurerm_storage_account" "main" {
  blob_properties {
    delete_retention_policy {
      days = 7
    }
  }
}

resource "azurerm_managed_disk" "main" {
  disk_encryption_set_id = "/subscriptions/x/des"
}

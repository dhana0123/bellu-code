resource "azurerm_managed_disk" "main" {
  encryption_settings {
    enabled = false
  }
}

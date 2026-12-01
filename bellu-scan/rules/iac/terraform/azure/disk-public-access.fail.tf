resource "azurerm_managed_disk" "main" {
  network_access_policy = "AllowAll"
}

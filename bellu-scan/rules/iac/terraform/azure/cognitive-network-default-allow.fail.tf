resource "azurerm_cognitive_account" "main" {
  network_acls {
    default_action = "Allow"
  }
}

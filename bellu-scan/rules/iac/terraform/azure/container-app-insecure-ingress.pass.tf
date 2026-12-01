resource "azurerm_container_app" "main" {
  ingress {
    allow_insecure_connections = false
  }
}

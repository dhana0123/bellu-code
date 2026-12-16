resource "azurerm_postgresql_server" "main" {
  ssl_minimal_tls_version_enforced = "TLS1_0"
}

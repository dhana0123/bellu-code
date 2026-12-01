resource "azurerm_mysql_server" "main" {
  ssl_minimal_tls_version_enforced = "TLS1_0"
}

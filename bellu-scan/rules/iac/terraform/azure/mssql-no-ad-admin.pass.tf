resource "azurerm_mssql_server" "main" {
  azuread_administrator {
    login_username = "admins"
  }
}

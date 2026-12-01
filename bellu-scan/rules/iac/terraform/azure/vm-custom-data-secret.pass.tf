resource "azurerm_linux_virtual_machine" "main" {
  custom_data = "echo hello"
}

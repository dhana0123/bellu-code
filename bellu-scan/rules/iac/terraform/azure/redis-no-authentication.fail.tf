resource "azurerm_redis_cache" "main" {
  redis_configuration {
    enable_authentication = false
  }
}

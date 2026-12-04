resource "google_redis_instance" "main" {
  transit_encryption_mode = "SERVER_AUTHENTICATION"
}

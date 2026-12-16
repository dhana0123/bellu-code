resource "google_storage_bucket_access_control" "main" {
  entity = "user-admin@example.com"
}

resource "google_storage_bucket" "main" {
  versioning {
    enabled = true
  }
}

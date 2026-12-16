resource "google_storage_bucket" "main" {
  logging {
    log_bucket = "logs"
  }
}

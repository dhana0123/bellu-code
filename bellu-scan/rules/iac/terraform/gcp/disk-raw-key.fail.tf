resource "google_compute_disk" "main" {
  disk_encryption_key {
    raw_key = "c2VjcmV0"
  }
}

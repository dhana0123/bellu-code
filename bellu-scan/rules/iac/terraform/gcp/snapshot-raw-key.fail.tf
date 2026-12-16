resource "google_compute_snapshot" "main" {
  snapshot_encryption_key {
    raw_key = "c2VjcmV0"
  }
}

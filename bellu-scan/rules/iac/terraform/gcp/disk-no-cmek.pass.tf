resource "google_compute_disk" "main" {
  disk_encryption_key {
    kms_key_self_link = "projects/p/keys/k"
  }
}

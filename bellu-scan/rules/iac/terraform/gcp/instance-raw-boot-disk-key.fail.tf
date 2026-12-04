resource "google_compute_instance" "main" {
  boot_disk {
    disk_encryption_key_raw = "c2VjcmV0"
  }
}

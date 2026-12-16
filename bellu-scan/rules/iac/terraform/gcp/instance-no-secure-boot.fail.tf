resource "google_compute_instance" "main" {
  shielded_instance_config {
    enable_secure_boot = false
  }
}

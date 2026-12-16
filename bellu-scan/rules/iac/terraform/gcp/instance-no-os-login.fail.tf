resource "google_compute_instance" "main" {
  metadata = { enable-oslogin = false }
}

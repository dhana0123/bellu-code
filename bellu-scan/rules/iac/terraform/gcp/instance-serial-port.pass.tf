resource "google_compute_instance" "main" {
  metadata = { serial-port-enable = false }
}

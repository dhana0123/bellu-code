resource "google_compute_instance" "main" {
  network_interface {
    access_config {
      nat_ip = "203.0.113.5"
    }
  }
}

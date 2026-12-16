resource "google_compute_firewall" "main" {
  allow {
    protocol = "all"
  }
}

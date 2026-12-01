resource "google_compute_firewall" "main" {
  source_ranges = ["10.0.0.0/8"]
  allow {
    protocol = "tcp"
    ports    = ["3389"]
  }
}

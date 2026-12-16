resource "google_compute_firewall" "main" {
  log_config {
    metadata = "INCLUDE_ALL_METADATA"
  }
}

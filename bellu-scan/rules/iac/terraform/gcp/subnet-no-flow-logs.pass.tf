resource "google_compute_subnetwork" "main" {
  log_config {
    aggregation_interval = "INTERVAL_5_SEC"
  }
}

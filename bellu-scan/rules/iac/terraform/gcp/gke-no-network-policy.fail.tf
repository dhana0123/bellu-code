resource "google_container_cluster" "main" {
  network_policy {
    enabled = false
  }
}

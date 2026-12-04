resource "google_container_node_pool" "main" {
  node_config {
    service_account = "nodes@p.iam.gserviceaccount.com"
  }
}

resource "google_container_cluster" "main" {
  node_config {
    service_account = "nodes@p.iam.gserviceaccount.com"
  }
}

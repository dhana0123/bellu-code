resource "google_container_cluster" "main" {
  workload_identity_config {
    workload_pool = "p.svc.id.goog"
  }
}

resource "google_container_node_pool" "main" {
  node_config {
    workload_metadata_config {
      mode = "GCE_METADATA"
    }
  }
}

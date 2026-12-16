resource "google_container_node_pool" "main" {
  management {
    auto_upgrade = false
  }
}

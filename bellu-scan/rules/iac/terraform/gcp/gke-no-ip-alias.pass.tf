resource "google_container_cluster" "main" {
  ip_allocation_policy {
    cluster_ipv4_cidr_block = "/16"
  }
}

resource "google_dataproc_cluster" "main" {
  cluster_config {
    gce_cluster_config {
      internal_ip_only = false
    }
  }
}

resource "google_container_cluster" "main" {
  monitoring_service = "monitoring.googleapis.com/kubernetes"
}

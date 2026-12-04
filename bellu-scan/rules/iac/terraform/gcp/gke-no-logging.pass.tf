resource "google_container_cluster" "main" {
  logging_service = "logging.googleapis.com/kubernetes"
}

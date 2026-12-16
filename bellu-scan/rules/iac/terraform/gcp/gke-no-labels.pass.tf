resource "google_container_cluster" "main" {
  resource_labels = { team = "platform" }
}

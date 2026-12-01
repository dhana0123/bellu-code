resource "google_container_cluster" "main" {
  release_channel {
    channel = "REGULAR"
  }
}

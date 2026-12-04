resource "google_compute_instance" "main" {
  service_account {
    scopes = ["cloud-platform"]
  }
}

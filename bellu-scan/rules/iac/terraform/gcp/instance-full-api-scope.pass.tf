resource "google_compute_instance" "main" {
  service_account {
    scopes = ["https://www.googleapis.com/auth/logging.write"]
  }
}

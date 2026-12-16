resource "google_compute_instance" "main" {
  service_account {
    email = "app@p.iam.gserviceaccount.com"
  }
}

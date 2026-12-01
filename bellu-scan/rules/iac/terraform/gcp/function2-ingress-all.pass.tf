resource "google_cloudfunctions2_function" "main" {
  service_config {
    ingress_settings = "ALLOW_INTERNAL_ONLY"
  }
}

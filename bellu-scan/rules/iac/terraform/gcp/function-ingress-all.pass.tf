resource "google_cloudfunctions_function" "main" {
  ingress_settings = "ALLOW_INTERNAL_ONLY"
}

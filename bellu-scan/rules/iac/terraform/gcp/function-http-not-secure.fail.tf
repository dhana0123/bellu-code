resource "google_cloudfunctions_function" "main" {
  https_trigger_security_level = "SECURE_OPTIONAL"
}

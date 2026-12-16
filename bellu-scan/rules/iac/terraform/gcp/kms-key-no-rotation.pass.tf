resource "google_kms_crypto_key" "main" {
  rotation_period = "7776000s"
}

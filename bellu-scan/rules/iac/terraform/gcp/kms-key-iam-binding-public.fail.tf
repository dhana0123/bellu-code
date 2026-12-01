resource "google_kms_crypto_key_iam_binding" "main" {
  members = ["allUsers"]
}

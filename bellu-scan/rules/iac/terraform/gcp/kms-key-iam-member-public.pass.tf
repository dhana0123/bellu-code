resource "google_kms_crypto_key_iam_member" "main" {
  member = "user:admin@example.com"
}

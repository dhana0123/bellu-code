resource "google_kms_key_ring_iam_member" "main" {
  member = "user:admin@example.com"
}

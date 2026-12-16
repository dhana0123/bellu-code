resource "google_storage_bucket_iam_member" "main" {
  member = "user:admin@example.com"
}

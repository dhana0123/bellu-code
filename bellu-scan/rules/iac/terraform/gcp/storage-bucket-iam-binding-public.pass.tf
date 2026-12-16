resource "google_storage_bucket_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

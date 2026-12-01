resource "google_cloudfunctions_function_iam_member" "main" {
  member = "user:admin@example.com"
}

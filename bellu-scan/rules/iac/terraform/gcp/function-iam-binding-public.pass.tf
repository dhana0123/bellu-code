resource "google_cloudfunctions_function_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

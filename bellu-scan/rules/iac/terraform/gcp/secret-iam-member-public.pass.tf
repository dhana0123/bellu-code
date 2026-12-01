resource "google_secret_manager_secret_iam_member" "main" {
  member = "user:admin@example.com"
}

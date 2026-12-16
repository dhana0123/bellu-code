resource "google_service_account_iam_member" "main" {
  member = "user:admin@example.com"
}

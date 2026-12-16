resource "google_cloud_run_service_iam_member" "main" {
  member = "user:admin@example.com"
}

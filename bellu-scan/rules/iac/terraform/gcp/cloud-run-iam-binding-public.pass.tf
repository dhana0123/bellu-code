resource "google_cloud_run_service_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

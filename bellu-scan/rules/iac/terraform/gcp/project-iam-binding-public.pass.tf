resource "google_project_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

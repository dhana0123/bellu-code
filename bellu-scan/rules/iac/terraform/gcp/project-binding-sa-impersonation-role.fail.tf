resource "google_project_iam_binding" "main" {
  role = "roles/iam.serviceAccountUser"
}

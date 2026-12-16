resource "google_artifact_registry_repository_iam_member" "main" {
  member = "user:admin@example.com"
}

resource "google_secret_manager_secret_iam_binding" "main" {
  members = ["allUsers"]
}

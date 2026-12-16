resource "google_compute_instance_iam_member" "main" {
  member = "user:admin@example.com"
}

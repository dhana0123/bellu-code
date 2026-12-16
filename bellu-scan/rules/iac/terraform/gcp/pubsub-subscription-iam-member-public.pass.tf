resource "google_pubsub_subscription_iam_member" "main" {
  member = "user:admin@example.com"
}

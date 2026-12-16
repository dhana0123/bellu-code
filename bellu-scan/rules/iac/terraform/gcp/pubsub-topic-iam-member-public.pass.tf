resource "google_pubsub_topic_iam_member" "main" {
  member = "user:admin@example.com"
}

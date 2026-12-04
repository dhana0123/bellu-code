resource "google_pubsub_topic_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

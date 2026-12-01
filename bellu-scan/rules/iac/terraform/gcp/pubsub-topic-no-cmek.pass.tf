resource "google_pubsub_topic" "main" {
  kms_key_name = "projects/p/keys/k"
}

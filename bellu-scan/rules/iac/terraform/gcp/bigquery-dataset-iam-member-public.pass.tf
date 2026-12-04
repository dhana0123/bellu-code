resource "google_bigquery_dataset_iam_member" "main" {
  member = "user:admin@example.com"
}

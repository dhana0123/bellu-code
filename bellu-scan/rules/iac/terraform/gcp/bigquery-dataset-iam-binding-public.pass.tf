resource "google_bigquery_dataset_iam_binding" "main" {
  members = ["user:admin@example.com"]
}

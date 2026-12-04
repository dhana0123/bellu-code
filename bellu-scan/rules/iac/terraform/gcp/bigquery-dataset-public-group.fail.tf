resource "google_bigquery_dataset" "main" {
  access {
    special_group = "allAuthenticatedUsers"
  }
}

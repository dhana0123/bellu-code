resource "google_bigquery_table" "main" {
  encryption_configuration {
    kms_key_name = "projects/p/keys/k"
  }
}

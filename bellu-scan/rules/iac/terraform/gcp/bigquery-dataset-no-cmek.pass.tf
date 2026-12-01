resource "google_bigquery_dataset" "main" {
  default_encryption_configuration {
    kms_key_name = "projects/p/keys/k"
  }
}

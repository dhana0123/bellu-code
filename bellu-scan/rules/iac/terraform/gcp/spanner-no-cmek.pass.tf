resource "google_spanner_database" "main" {
  encryption_config {
    kms_key_name = "projects/p/keys/k"
  }
}

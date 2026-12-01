resource "google_storage_bucket" "main" {
  encryption {
    default_kms_key_name = "projects/p/locations/l/keyRings/r/cryptoKeys/k"
  }
}

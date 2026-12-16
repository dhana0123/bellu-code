resource "google_container_cluster" "main" {
  database_encryption {
    state = "DECRYPTED"
  }
}

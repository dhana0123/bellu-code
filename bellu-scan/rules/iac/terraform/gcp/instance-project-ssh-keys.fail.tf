resource "google_compute_instance" "main" {
  metadata = { block-project-ssh-keys = false }
}

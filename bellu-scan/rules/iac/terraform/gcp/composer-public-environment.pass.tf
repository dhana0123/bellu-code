resource "google_composer_environment" "main" {
  config {
    private_environment_config {
      enable_private_endpoint = true
    }
  }
}

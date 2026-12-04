resource "google_dns_managed_zone" "main" {
  dnssec_config {
    default_key_specs {
      algorithm = "rsasha256"
    }
  }
}

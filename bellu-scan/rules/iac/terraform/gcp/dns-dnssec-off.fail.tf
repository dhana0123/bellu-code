resource "google_dns_managed_zone" "main" {
  dnssec_config {
    state = "off"
  }
}

resource "google_compute_target_https_proxy" "main" {
  ssl_policy = "projects/p/global/sslPolicies/s"
}

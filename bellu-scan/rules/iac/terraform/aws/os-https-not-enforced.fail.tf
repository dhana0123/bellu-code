resource "aws_opensearch_domain" "main" {
  domain_endpoint_options {
    enforce_https = false
  }
}

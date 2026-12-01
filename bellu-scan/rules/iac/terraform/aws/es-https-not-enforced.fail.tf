resource "aws_elasticsearch_domain" "main" {
  domain_endpoint_options {
    enforce_https = false
  }
}

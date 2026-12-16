resource "aws_elasticsearch_domain" "main" {
  encrypt_at_rest {
    enabled = false
  }
}

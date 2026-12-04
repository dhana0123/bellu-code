resource "aws_opensearch_domain" "main" {
  encrypt_at_rest {
    enabled = false
  }
}

resource "aws_opensearch_domain" "main" {
  node_to_node_encryption {
    enabled = false
  }
}

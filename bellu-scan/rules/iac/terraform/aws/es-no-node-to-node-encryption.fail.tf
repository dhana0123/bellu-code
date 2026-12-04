resource "aws_elasticsearch_domain" "main" {
  node_to_node_encryption {
    enabled = false
  }
}

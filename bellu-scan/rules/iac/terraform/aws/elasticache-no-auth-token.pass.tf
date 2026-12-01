resource "aws_elasticache_replication_group" "main" {
  auth_token = "${var.token}"
}

resource "aws_rds_cluster" "main" {
  enabled_cloudwatch_logs_exports = ["audit"]
}

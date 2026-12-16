resource "aws_neptune_cluster" "main" {
  enable_cloudwatch_logs_exports = ["audit"]
}

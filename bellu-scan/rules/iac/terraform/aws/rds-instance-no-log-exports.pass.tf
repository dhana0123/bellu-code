resource "aws_db_instance" "main" {
  enabled_cloudwatch_logs_exports = ["audit"]
}

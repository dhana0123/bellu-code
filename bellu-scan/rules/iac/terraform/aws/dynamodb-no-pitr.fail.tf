resource "aws_dynamodb_table" "main" {
  point_in_time_recovery {
    enabled = false
  }
}

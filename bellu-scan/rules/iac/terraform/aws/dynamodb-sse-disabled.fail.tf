resource "aws_dynamodb_table" "main" {
  server_side_encryption {
    enabled = false
  }
}

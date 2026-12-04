resource "aws_s3_bucket" "main" {
  logging {
    target_bucket = "logs"
  }
}

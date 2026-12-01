resource "aws_s3_bucket" "main" {
  versioning {
    enabled = false
  }
}

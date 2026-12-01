resource "aws_s3_bucket_versioning" "main" {
  versioning_configuration {
    status = "Suspended"
  }
}

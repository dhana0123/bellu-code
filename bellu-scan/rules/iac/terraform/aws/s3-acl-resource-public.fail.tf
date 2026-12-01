resource "aws_s3_bucket_acl" "main" {
  acl = "public-read"
}

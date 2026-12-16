resource "aws_cloudfront_distribution" "main" {
  logging_config {
    bucket = "logs.s3.amazonaws.com"
  }
}

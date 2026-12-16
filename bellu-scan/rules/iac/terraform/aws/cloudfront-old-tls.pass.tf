resource "aws_cloudfront_distribution" "main" {
  viewer_certificate {
    minimum_protocol_version = "TLSv1.2_2018"
  }
}

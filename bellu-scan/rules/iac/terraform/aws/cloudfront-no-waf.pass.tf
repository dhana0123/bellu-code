resource "aws_cloudfront_distribution" "main" {
  web_acl_id = "arn:aws:wafv2:us-east-1:111122223333:global/webacl/a/b"
}

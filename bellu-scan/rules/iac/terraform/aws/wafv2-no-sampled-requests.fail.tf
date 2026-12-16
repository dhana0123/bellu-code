resource "aws_wafv2_web_acl" "main" {
  visibility_config {
    sampled_requests_enabled = false
  }
}

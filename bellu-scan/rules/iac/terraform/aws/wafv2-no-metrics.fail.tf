resource "aws_wafv2_web_acl" "main" {
  visibility_config {
    cloudwatch_metrics_enabled = false
  }
}

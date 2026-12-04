resource "aws_cloudtrail" "main" {
  include_global_service_events = false
}

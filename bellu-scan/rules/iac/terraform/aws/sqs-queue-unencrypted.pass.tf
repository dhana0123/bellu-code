resource "aws_sqs_queue" "main" {
  name                    = "jobs"
  sqs_managed_sse_enabled = true
}

resource "aws_mq_broker" "main" {
  logs {
    general = false
  }
}

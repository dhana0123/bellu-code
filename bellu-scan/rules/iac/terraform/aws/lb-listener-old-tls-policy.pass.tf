resource "aws_lb_listener" "main" {
  ssl_policy = "ELBSecurityPolicy-TLS13-1-2-2021-06"
}

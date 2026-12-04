resource "aws_lb_listener" "main" {
  ssl_policy = "ELBSecurityPolicy-2016-08"
}

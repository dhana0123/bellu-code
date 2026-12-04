resource "aws_lb_listener" "main" {
  protocol = "HTTP"
  port     = 80
  default_action {
    type = "redirect"
  }
}

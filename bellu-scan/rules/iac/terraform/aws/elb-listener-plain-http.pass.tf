resource "aws_elb" "main" {
  listener {
    lb_protocol = "https"
  }
}

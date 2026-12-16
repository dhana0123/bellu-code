resource "aws_security_group_rule" "main" {
  type = "ingress"
  cidr_blocks = ["0.0.0.0/0"]
}

resource "aws_security_group" "main" {
  ingress {
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_security_group" "main" {
  egress {
    cidr_blocks = ["0.0.0.0/0"]
  }
}

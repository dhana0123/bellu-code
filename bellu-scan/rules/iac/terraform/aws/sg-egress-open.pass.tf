resource "aws_security_group" "main" {
  egress {
    cidr_blocks = ["10.0.0.0/8"]
  }
}

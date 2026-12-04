resource "aws_security_group" "main" {
  ingress {
    ipv6_cidr_blocks = ["::/0"]
  }
}

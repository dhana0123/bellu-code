resource "aws_vpc_security_group_ingress_rule" "main" {
  cidr_ipv6 = "fd00::/8"
}

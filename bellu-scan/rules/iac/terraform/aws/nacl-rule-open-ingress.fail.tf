resource "aws_network_acl_rule" "main" {
  egress = false
  rule_action = "allow"
  cidr_block = "0.0.0.0/0"
}

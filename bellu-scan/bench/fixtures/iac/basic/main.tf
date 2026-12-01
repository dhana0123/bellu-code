resource "aws_s3_bucket" "logs" {
  bucket = "bench-logs"
}
resource "aws_s3_bucket" "public" {
  bucket = "bench-public"
  acl    = "public-read"
  logging {
    target_bucket = "bench-logs"
  }
}
resource "aws_security_group_rule" "ssh" {
  type              = "ingress"
  from_port         = 22
  to_port           = 22
  protocol          = "tcp"
  cidr_blocks       = ["0.0.0.0/0"]
  security_group_id = "sg-0123"
}

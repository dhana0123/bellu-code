resource "aws_ami" "main" {
  ebs_block_device {
    encrypted = false
  }
}

resource "aws_instance" "main" {
  ebs_block_device {
    encrypted = true
  }
}

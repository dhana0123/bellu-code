resource "aws_instance" "main" {
  root_block_device {
    encrypted = false
  }
}

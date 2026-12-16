resource "aws_launch_configuration" "main" {
  root_block_device {
    encrypted = false
  }
}

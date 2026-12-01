resource "aws_launch_template" "main" {
  block_device_mappings {
    ebs {
      encrypted = false
    }
  }
}

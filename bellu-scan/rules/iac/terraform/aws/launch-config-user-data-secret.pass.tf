resource "aws_launch_configuration" "main" {
  user_data = "echo hello"
}

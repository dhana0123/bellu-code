resource "aws_instance" "main" {
  user_data = "echo hello"
}

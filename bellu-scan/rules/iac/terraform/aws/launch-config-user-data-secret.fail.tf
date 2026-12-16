resource "aws_launch_configuration" "main" {
  user_data = "export AWS_SECRET_ACCESS_KEY=abcd"
}

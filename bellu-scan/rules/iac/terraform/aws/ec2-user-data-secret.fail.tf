resource "aws_instance" "main" {
  user_data = "export AWS_SECRET_ACCESS_KEY=abcd"
}

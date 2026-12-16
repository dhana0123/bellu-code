resource "aws_lambda_permission" "main" {
  principal = "apigateway.amazonaws.com"
}

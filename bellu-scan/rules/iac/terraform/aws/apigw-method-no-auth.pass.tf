resource "aws_api_gateway_method" "main" {
  http_method = "GET"
  authorization = "AWS_IAM"
}

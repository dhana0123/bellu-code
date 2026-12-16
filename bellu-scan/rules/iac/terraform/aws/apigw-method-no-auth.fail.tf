resource "aws_api_gateway_method" "main" {
  http_method = "GET"
  authorization = "NONE"
}

resource "aws_api_gateway_stage" "main" {
  access_log_settings {
    destination_arn = "arn:aws:logs:eu-west-1:111122223333:log-group:a"
  }
}

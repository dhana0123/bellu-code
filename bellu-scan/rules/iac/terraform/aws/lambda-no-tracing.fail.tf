resource "aws_lambda_function" "main" {
  tracing_config {
    mode = "PassThrough"
  }
}

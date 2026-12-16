resource "aws_instance" "main" {
  metadata_options {
    http_tokens = "required"
  }
}

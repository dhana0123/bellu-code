resource "aws_sqs_queue_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}
EOT
}

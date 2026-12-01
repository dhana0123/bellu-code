resource "aws_sns_topic_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}
EOT
}

resource "aws_s3_bucket_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}
EOT
}

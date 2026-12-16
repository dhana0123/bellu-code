resource "aws_iam_role" "main" {
  assume_role_policy = <<EOT
{"Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123456789012:root"},"Action":"s3:GetObject","Resource":"*"}]}
EOT
}

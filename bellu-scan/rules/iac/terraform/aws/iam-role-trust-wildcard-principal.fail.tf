resource "aws_iam_role" "main" {
  assume_role_policy = <<EOT
{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"*"}]}
EOT
}

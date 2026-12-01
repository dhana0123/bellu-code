resource "aws_iam_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}
EOT
}

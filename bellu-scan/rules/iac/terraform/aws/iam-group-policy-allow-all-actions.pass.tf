resource "aws_iam_group_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}
EOT
}

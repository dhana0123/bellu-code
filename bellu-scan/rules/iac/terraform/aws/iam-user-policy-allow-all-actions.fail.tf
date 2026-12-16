resource "aws_iam_user_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}
EOT
}

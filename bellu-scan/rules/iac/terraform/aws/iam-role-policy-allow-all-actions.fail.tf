resource "aws_iam_role_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}
EOT
}

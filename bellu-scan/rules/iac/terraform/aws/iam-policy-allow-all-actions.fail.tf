resource "aws_iam_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}
EOT
}

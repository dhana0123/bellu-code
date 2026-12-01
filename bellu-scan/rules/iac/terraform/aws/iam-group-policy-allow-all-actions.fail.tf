resource "aws_iam_group_policy" "main" {
  policy = <<EOT
{"Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}
EOT
}

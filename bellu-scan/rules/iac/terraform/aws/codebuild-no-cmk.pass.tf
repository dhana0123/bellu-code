resource "aws_codebuild_project" "main" {
  encryption_key = "arn:aws:kms:eu-west-1:111122223333:key/abc"
}

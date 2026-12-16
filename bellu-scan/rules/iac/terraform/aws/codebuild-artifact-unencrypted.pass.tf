resource "aws_codebuild_project" "main" {
  artifacts {
    encryption_disabled = false
  }
}

resource "aws_ecr_repository" "main" {
  encryption_configuration {
    encryption_type = "AES256"
  }
}

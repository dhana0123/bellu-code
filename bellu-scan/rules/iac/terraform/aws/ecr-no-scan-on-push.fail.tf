resource "aws_ecr_repository" "main" {
  image_scanning_configuration {
    scan_on_push = false
  }
}

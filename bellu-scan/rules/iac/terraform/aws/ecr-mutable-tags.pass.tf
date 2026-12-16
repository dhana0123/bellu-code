resource "aws_ecr_repository" "main" {
  image_tag_mutability = "IMMUTABLE"
}

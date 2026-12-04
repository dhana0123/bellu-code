resource "aws_athena_workgroup" "main" {
  configuration {
    enforce_workgroup_configuration = false
  }
}

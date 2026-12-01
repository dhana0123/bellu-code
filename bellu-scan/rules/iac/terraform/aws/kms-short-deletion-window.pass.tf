resource "aws_kms_key" "main" {
  deletion_window_in_days = 14
}

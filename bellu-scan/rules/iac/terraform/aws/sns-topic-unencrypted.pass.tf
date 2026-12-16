resource "aws_sns_topic" "main" {
  kms_master_key_id = "alias/aws/sns"
}

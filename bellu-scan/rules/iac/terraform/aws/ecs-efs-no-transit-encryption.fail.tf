resource "aws_ecs_task_definition" "main" {
  volume {
    efs_volume_configuration {
      transit_encryption = "DISABLED"
    }
  }
}

resource "aws_ecs_task_definition" "main" {
  network_mode = "awsvpc"
}

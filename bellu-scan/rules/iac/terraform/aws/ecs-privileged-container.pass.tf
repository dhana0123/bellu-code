resource "aws_ecs_task_definition" "main" {
  container_definitions = "[{\"name\":\"a\",\"privileged\":false}]"
}

resource "aws_ecs_service" "main" {
  network_configuration {
    assign_public_ip = false
  }
}

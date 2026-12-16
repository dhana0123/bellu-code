resource "aws_eks_cluster" "main" {
  encryption_config {
    resources = ["secrets"]
  }
}

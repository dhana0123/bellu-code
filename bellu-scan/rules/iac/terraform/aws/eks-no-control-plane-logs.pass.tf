resource "aws_eks_cluster" "main" {
  enabled_cluster_log_types = ["api", "audit"]
}

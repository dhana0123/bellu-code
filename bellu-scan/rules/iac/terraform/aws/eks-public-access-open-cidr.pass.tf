resource "aws_eks_cluster" "main" {
  vpc_config {
    public_access_cidrs = ["10.0.0.0/8"]
  }
}

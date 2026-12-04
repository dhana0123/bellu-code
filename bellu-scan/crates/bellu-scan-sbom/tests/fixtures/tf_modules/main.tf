terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
    random = { source = "hashicorp/random", version = "= 3.6.0" }
    legacy = "~> 2.0"
    nosrc  = {}
  }
}

# module "commented" { source = "x/y/z" }
module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "5.1.2"
}

module "unpinned" {
  source = "terraform-aws-modules/s3-bucket/aws"
}

module "ranged" {
  source  = "registry.example.com/org/name/provider"
  version = ">= 1.0, < 2.0"
}

module "local" {
  source = "./modules/local"
}

module "git" {
  source = "git::https://github.com/example/tf-mod.git//modules/x?ref=v1.4.0"
}

module "gitlab" {
  source = "git::https://gitlab.com/example/tf-mod.git"
}

module "gh_short" {
  source = "github.com/example/short"
}

module "s3" {
  source = "s3::https://s3.amazonaws.com/bucket/mod.zip"
}

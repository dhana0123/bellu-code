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
  source  = "terraform
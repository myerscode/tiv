terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

resource "aws_kms_key" "data" {
  description             = "Brew & Bean data at rest"
  enable_key_rotation     = true
  deletion_window_in_days = 30

  tags = var.tags
}

module "network" {
  source = "./modules/network"

  subnet_count = 3
  tags         = var.tags
}

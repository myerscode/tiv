terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

variable "bucket_name" {
  type        = string
  description = "Name of the assets bucket."
}

data "aws_caller_identity" "current" {}

resource "aws_s3_bucket" "assets" {
  bucket = var.bucket_name
}

output "bucket_arn" {
  value = aws_s3_bucket.assets.arn
}

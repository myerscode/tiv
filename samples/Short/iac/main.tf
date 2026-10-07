terraform {
  required_version = ">= 1.13.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

provider "aws" {
  region = var.region
}

locals {
  tags = {
    app = "brew-and-bean"
  }
}

resource "aws_s3_bucket" "website" {
  bucket = "brew-and-bean-site"
  tags   = local.tags
}

resource "aws_s3_bucket_website_configuration" "website" {
  bucket = aws_s3_bucket.website.id

  index_document {
    suffix = "index.html"
  }

  error_document {
    key = "error.html"
  }
}

resource "aws_s3_bucket_policy" "website" {
  bucket = aws_s3_bucket.website.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "PublicRead"
      Effect    = "Allow"
      Principal = "*"
      Action    = "s3:GetObject"
      Resource  = "${aws_s3_bucket.website.arn}/*"
    }]
  })
}

resource "aws_route53_zone" "shop" {
  name = "brewandbean.coffee"
  tags = local.tags
}

resource "aws_route53_record" "www" {
  zone_id = aws_route53_zone.shop.zone_id
  name    = "www.brewandbean.coffee"
  type    = "A"

  alias {
    name                   = aws_s3_bucket_website_configuration.website.website_endpoint
    zone_id                = "Z3AQBSTGFYJSTF"
    evaluate_target_health = false
  }
}

resource "aws_route53_record" "apex" {
  zone_id = aws_route53_zone.shop.zone_id
  name    = "brewandbean.coffee"
  type    = "A"

  alias {
    name                   = aws_s3_bucket_website_configuration.website.website_endpoint
    zone_id                = "Z3AQBSTGFYJSTF"
    evaluate_target_health = false
  }
}

resource "aws_dynamodb_table" "preorders" {
  name         = "preorders"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "order_id"

  attribute {
    name = "order_id"
    type = "S"
  }

  tags = local.tags
}

resource "aws_ssm_parameter" "menu_version" {
  name  = "/brew-and-bean/menu-version"
  type  = "String"
  value = "3"
}

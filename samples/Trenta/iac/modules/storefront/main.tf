terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.0"
    }
  }
}

resource "random_id" "suffix" {
  byte_length = 6

  keepers = {
    bucket = var.bucket_name
  }
}

resource "aws_s3_bucket" "website" {
  bucket = var.bucket_name
  tags   = var.tags
}

resource "aws_s3_bucket_website_configuration" "website" {
  bucket = aws_s3_bucket.website.id

  index_document {
    suffix = "index.html"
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

resource "aws_route53_record" "www" {
  zone_id = var.zone_id
  name    = "www.brewandbean.coffee"
  type    = "CNAME"
  ttl     = 300
  records = [aws_s3_bucket_website_configuration.website.website_endpoint]
}

resource "aws_s3_object" "app_config" {
  bucket       = aws_s3_bucket.website.id
  key          = "config.json"
  content_type = "application/json"
  content = jsonencode({
    apiEndpoint = var.api_endpoint
    menuVersion = 5
  })
}

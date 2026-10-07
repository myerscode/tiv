terraform {
  required_version = ">= 1.13.0"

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

provider "aws" {
  region = var.region
}

locals {
  tags = {
    app = "brew-and-bean"
  }
}

data "aws_region" "current" {}

data "aws_caller_identity" "current" {}

data "aws_iam_policy_document" "lambda_assume" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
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

resource "aws_dynamodb_table" "loyalty_cards" {
  name         = "loyalty-cards"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "customer_id"

  attribute {
    name = "customer_id"
    type = "S"
  }

  tags = local.tags
}

resource "aws_route53_zone" "shop" {
  name = "brewandbean.coffee"
  tags = local.tags
}

resource "aws_ssm_parameter" "store_hours" {
  for_each = var.store_hours

  name        = "/brew-and-bean/stores/${each.key}/hours"
  description = "Opening hours for the ${each.key} store"
  type        = "String"
  value       = each.value

  tags = merge(local.tags, {
    store = each.key
  })
}

module "notifications" {
  source = "./modules/notifications"

  tags = local.tags
}

module "ordering" {
  source = "./modules/ordering"

  assume_role_json  = data.aws_iam_policy_document.lambda_assume.json
  orders_table_arn  = aws_dynamodb_table.preorders.arn
  orders_table_name = aws_dynamodb_table.preorders.name
  loyalty_table_arn = aws_dynamodb_table.loyalty_cards.arn
  tags              = local.tags
}

module "analytics" {
  source = "./modules/analytics"

  assume_role_json = data.aws_iam_policy_document.lambda_assume.json
  alerts_queue_arn = module.notifications.alerts_queue_arn
  tags             = local.tags
}

module "storefront" {
  source = "./modules/storefront"

  zone_id      = aws_route53_zone.shop.zone_id
  api_endpoint = module.ordering.api_endpoint
  tags         = local.tags
}

module "platform" {
  source = "./modules/platform"

  tags = local.tags
}

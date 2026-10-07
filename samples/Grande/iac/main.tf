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

resource "aws_dynamodb_table" "menu_items" {
  name         = "menu-items"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "item_id"

  attribute {
    name = "item_id"
    type = "S"
  }

  tags = local.tags
}

resource "aws_route53_zone" "shop" {
  name = "brewandbean.coffee"
  tags = local.tags
}

resource "aws_budgets_budget" "monthly" {
  name         = "brew-and-bean-monthly"
  account_id   = data.aws_caller_identity.current.account_id
  budget_type  = "COST"
  limit_amount = "180.0"
  limit_unit   = "USD"
  time_unit    = "MONTHLY"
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

module "storefront" {
  source = "./modules/storefront"

  zone_id = aws_route53_zone.shop.zone_id
  tags    = local.tags
}

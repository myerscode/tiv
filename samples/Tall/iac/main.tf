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
    zone_id                = aws_s3_bucket.website.id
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

resource "aws_sns_topic" "order_placed" {
  name = "order-placed"
  tags = local.tags
}

resource "aws_apigatewayv2_api" "orders" {
  name          = "brew-and-bean-orders"
  protocol_type = "HTTP"
  tags          = local.tags
}

resource "aws_apigatewayv2_stage" "orders" {
  api_id      = aws_apigatewayv2_api.orders.id
  name        = "$default"
  auto_deploy = true
}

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

resource "aws_iam_role" "take_order" {
  name               = "take-order"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume.json
  tags               = local.tags
}

data "aws_iam_policy_document" "take_order" {
  statement {
    sid       = "TakeOrders"
    effect    = "Allow"
    actions   = ["dynamodb:PutItem", "dynamodb:GetItem"]
    resources = [aws_dynamodb_table.preorders.arn, aws_dynamodb_table.loyalty_cards.arn]
  }

  statement {
    sid       = "AnnounceOrders"
    effect    = "Allow"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.order_placed.arn]
  }
}

resource "aws_iam_role_policy" "take_order" {
  name   = "take-order"
  role   = aws_iam_role.take_order.id
  policy = data.aws_iam_policy_document.take_order.json
}

resource "aws_lambda_function" "take_order" {
  function_name = "take-order"
  role          = aws_iam_role.take_order.arn
  handler       = "index.handler"
  runtime       = "nodejs20.x"
  architectures = ["arm64"]
  memory_size   = 256
  timeout       = 15
  filename      = "take-order.zip"

  environment {
    variables = {
      ORDERS_TABLE  = aws_dynamodb_table.preorders.name
      TOPIC_ARN     = aws_sns_topic.order_placed.arn
      LOYALTY_TABLE = aws_dynamodb_table.loyalty_cards.name
    }
  }

  tags = local.tags
}

resource "aws_lambda_permission" "api_invoke" {
  statement_id  = "AllowOrdersApi"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.take_order.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.orders.execution_arn}/*/*"
}

resource "aws_cloudwatch_log_group" "take_order" {
  name              = "/aws/lambda/${aws_lambda_function.take_order.function_name}"
  retention_in_days = 14
  tags              = local.tags
}

resource "aws_cloudwatch_metric_alarm" "take_order_errors" {
  alarm_name          = "take-order-errors"
  alarm_description   = "The espresso machine of lambdas is throwing errors"
  namespace           = "AWS/Lambda"
  metric_name         = "Errors"
  statistic           = "Sum"
  comparison_operator = "GreaterThanThreshold"
  threshold           = 5
  period              = 300
  evaluation_periods  = 2
  treat_missing_data  = "notBreaching"

  dimensions = {
    FunctionName = aws_lambda_function.take_order.function_name
  }
}

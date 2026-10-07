terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

resource "aws_apigatewayv2_api" "orders" {
  name          = "brew-and-bean-orders"
  protocol_type = "HTTP"
  tags          = var.tags
}

resource "aws_apigatewayv2_stage" "orders" {
  api_id      = aws_apigatewayv2_api.orders.id
  name        = "$default"
  auto_deploy = true

  default_route_settings {
    throttling_burst_limit = 100
    throttling_rate_limit  = 50
  }
}

resource "aws_iam_role" "take_order" {
  name               = "take-order"
  assume_role_policy = var.assume_role_json
  tags               = var.tags
}

resource "aws_iam_role_policy" "take_order" {
  name = "take-order"
  role = aws_iam_role.take_order.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid      = "Orders"
      Effect   = "Allow"
      Action   = ["dynamodb:PutItem", "dynamodb:GetItem"]
      Resource = [var.orders_table_arn, var.loyalty_table_arn]
    }]
  })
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
      ORDERS_TABLE  = var.orders_table_name
      LOYALTY_TABLE = "loyalty-cards"
      WEBHOOK_URL   = "https://hooks.brewandbean.coffee/orders"
    }
  }

  tags = var.tags
}

resource "aws_lambda_permission" "api_invoke" {
  statement_id  = "AllowAPIGateway"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.take_order.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.orders.execution_arn}/*/*"
}

resource "aws_cloudwatch_log_group" "take_order" {
  name              = "/aws/lambda/${aws_lambda_function.take_order.function_name}"
  retention_in_days = 14
  tags              = var.tags
}

resource "aws_ssm_parameter" "stripe_api_key" {
  name  = "/brew-and-bean/stripe-api-key"
  type  = "SecureString"
  value = var.stripe_api_key
  tags  = var.tags
}

output "website_url" {
  description = "The public URL of the storefront."
  value       = "http://${aws_route53_record.www.name}"
}

output "order_api_endpoint" {
  description = "The HTTPS endpoint orders are posted to."
  value       = aws_apigatewayv2_api.orders.api_endpoint
}

output "orders_table_name" {
  description = "The DynamoDB table orders are written to."
  value       = aws_dynamodb_table.preorders.name
}

output "ops_webhook_secret" {
  description = "Shared secret for the operations webhook."
  value       = var.ops_webhook_secret
  sensitive   = true
}

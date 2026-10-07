output "website_url" {
  description = "The public URL of the storefront."
  value       = "http://${module.storefront.record_name}"
}

output "order_api_endpoint" {
  description = "The HTTPS endpoint orders are posted to."
  value       = module.ordering.api_endpoint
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

output "data_lake_bucket" {
  description = "The S3 bucket orders are exported to."
  value       = module.analytics.data_lake_bucket
}

output "vpc_id" {
  description = "ID of the platform VPC."
  value       = module.platform.vpc_id
}

output "store_count" {
  description = "How many stores have opening hours configured."
  value       = length(var.store_hours)
}

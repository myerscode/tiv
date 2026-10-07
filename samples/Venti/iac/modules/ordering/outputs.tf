output "api_endpoint" {
  description = "The HTTPS endpoint of the orders API."
  value       = aws_apigatewayv2_api.orders.api_endpoint
}

output "function_name" {
  description = "Name of the take-order Lambda function."
  value       = aws_lambda_function.take_order.function_name
}

output "alerts_queue_arn" {
  description = "ARN of the barista alerts queue."
  value       = aws_sqs_queue.barista_alerts.arn
}

output "vpc_id" {
  description = "ID of the platform VPC."
  value       = module.network.vpc_id
}

output "kms_key_arn" {
  description = "ARN of the data-at-rest KMS key."
  value       = aws_kms_key.data.arn
}

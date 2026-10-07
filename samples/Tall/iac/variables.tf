variable "region" {
  description = "AWS region the coffee shop's infrastructure lives in."
  type        = string
  default     = "us-east-1"
}

variable "ops_webhook_secret" {
  description = "Shared secret for the operations webhook."
  type        = string
  default     = "brew-shhh-4242"
  sensitive   = true
}

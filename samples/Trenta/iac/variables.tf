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

variable "store_hours" {
  description = "Opening hours per store, keyed by store name."
  type        = map(string)
  default = {
    downtown = "07:00-19:00"
    uptown   = "06:30-20:00"
    airport  = "05:00-22:00"
  }
}

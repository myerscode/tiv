variable "assume_role_json" {
  description = "Assume-role policy JSON the take-order role trusts."
  type        = string
}

variable "orders_table_arn" {
  description = "ARN of the pre-orders table the function writes to."
  type        = string
}

variable "orders_table_name" {
  description = "Name of the pre-orders table, passed to the function."
  type        = string
}

variable "loyalty_table_arn" {
  description = "ARN of the loyalty-cards table the function reads."
  type        = string
}

variable "stripe_api_key" {
  description = "Stripe secret key stored in SSM for the function."
  type        = string
  default     = "sk_live_51ExAmPlE00brewAndBeanNotARealKey0000000000"
  sensitive   = true
}

variable "tags" {
  description = "Tags applied to every resource in the module."
  type        = map(string)
  default     = {}
}

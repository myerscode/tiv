variable "cidr_block" {
  description = "The VPC's CIDR block."
  type        = string
  default     = "10.42.0.0/16"
}

variable "subnet_count" {
  description = "How many private subnets to carve out, one per AZ."
  type        = number
  default     = 2
}

variable "tags" {
  description = "Tags applied to every resource in the module."
  type        = map(string)
  default     = {}
}

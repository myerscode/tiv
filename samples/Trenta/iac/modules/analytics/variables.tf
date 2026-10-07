variable "assume_role_json" {
  description = "Assume-role policy JSON the export-orders role trusts."
  type        = string
}

variable "alerts_queue_arn" {
  description = "ARN of the alerts queue the exporter consumes."
  type        = string
}

variable "tags" {
  description = "Tags applied to every resource in the module."
  type        = map(string)
  default     = {}
}

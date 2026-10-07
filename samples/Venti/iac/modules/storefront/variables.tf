variable "zone_id" {
  description = "Hosted zone ID the www record is created in."
  type        = string
}

variable "bucket_name" {
  description = "Name of the website bucket."
  type        = string
  default     = "brew-and-bean-site"
}

variable "api_endpoint" {
  description = "Orders API endpoint written into the app's config blob."
  type        = string
}

variable "tags" {
  description = "Tags applied to every resource in the module."
  type        = map(string)
  default     = {}
}

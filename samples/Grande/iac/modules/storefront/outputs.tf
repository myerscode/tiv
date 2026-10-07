output "record_name" {
  description = "The www record's fully qualified name."
  value       = aws_route53_record.www.name
}

output "bucket" {
  description = "Name of the website bucket."
  value       = aws_s3_bucket.website.bucket
}

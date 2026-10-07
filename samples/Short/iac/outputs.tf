output "website_url" {
  description = "The public URL of the storefront."
  value       = "http://${aws_route53_record.www.name}"
}

output "name_servers" {
  description = "The hosted zone's name servers, for delegating the domain."
  value       = aws_route53_zone.shop.name_servers
}

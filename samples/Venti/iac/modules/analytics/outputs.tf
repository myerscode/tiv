output "data_lake_bucket" {
  description = "Name of the data-lake bucket."
  value       = aws_s3_bucket.data_lake.bucket
}

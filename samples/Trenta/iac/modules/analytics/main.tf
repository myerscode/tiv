terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

resource "aws_s3_bucket" "data_lake" {
  bucket = "brew-and-bean-data-lake"
  tags   = var.tags
}

resource "aws_iam_role" "export_orders" {
  name               = "export-orders"
  assume_role_policy = var.assume_role_json
  tags               = var.tags
}

resource "aws_iam_role_policy" "export_orders" {
  name = "export-orders"
  role = aws_iam_role.export_orders.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "WriteDataLake"
        Effect   = "Allow"
        Action   = ["s3:PutObject"]
        Resource = "${aws_s3_bucket.data_lake.arn}/*"
      },
      {
        Sid      = "ConsumeAlerts"
        Effect   = "Allow"
        Action   = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes"]
        Resource = var.alerts_queue_arn
      },
    ]
  })
}

resource "aws_lambda_function" "export_orders" {
  function_name = "export-orders"
  role          = aws_iam_role.export_orders.arn
  handler       = "index.handler"
  runtime       = "nodejs20.x"
  architectures = ["arm64"]
  memory_size   = 128
  timeout       = 15
  filename      = "export-orders.zip"

  environment {
    variables = {
      DATA_LAKE_BUCKET = aws_s3_bucket.data_lake.bucket
    }
  }

  tags = var.tags
}

resource "aws_lambda_event_source_mapping" "export_orders" {
  event_source_arn = var.alerts_queue_arn
  function_name    = aws_lambda_function.export_orders.arn
  batch_size       = 10
  enabled          = true
}

resource "aws_s3_bucket_lifecycle_configuration" "data_lake" {
  bucket = aws_s3_bucket.data_lake.id

  rule {
    id     = "espresso-yourself-to-glacier"
    status = "Enabled"

    filter {}

    transition {
      days          = 90
      storage_class = "GLACIER"
    }
  }
}

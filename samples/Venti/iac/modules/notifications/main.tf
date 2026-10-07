terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

resource "aws_sqs_queue" "barista_alerts" {
  name       = "barista-alerts.fifo"
  fifo_queue = true
  tags       = var.tags
}

resource "aws_cloudwatch_event_rule" "order_placed" {
  name = "order-placed"
  event_pattern = jsonencode({
    source        = ["shop.orders"]
    "detail-type" = ["OrderPlaced"]
  })
  tags = var.tags
}

resource "aws_cloudwatch_event_target" "alerts" {
  rule      = aws_cloudwatch_event_rule.order_placed.name
  target_id = "barista-alerts"
  arn       = aws_sqs_queue.barista_alerts.arn
}

resource "aws_cloudwatch_metric_alarm" "alert_backlog" {
  alarm_name          = "barista-alerts-backlog"
  alarm_description   = "Orders are piling up faster than the baristas can pour"
  namespace           = "AWS/SQS"
  metric_name         = "ApproximateNumberOfMessagesVisible"
  statistic           = "Sum"
  comparison_operator = "GreaterThanThreshold"
  threshold           = 25
  period              = 300
  evaluation_periods  = 2
  treat_missing_data  = "notBreaching"

  dimensions = {
    QueueName = aws_sqs_queue.barista_alerts.name
  }
}

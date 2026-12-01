terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

variable "region" {
  type    = string
  default = "eu-north-1"
}

variable "name" {
  type    = string
  default = "prod-sim"
}

variable "budget_daily_usd" {
  description = "Денний бюджет: приблизно пів доби роботи стенда"
  type        = number
  default     = 6
}

variable "budget_email" {
  description = "Необов'язково: пошта для підписки на SNS. Порожньо = лише топік, підписку додаєш сам"
  type        = string
  default     = ""
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      Project   = var.name
      Owner     = "me"
      TTL       = "ephemeral"
      ManagedBy = "terraform"
    }
  }
}

data "aws_caller_identity" "me" {}

# State лежить окремо від решти: останнім знищується, першим створюється
resource "aws_kms_key" "state" {
  description             = "${var.name} terraform state"
  deletion_window_in_days = 7
  enable_key_rotation     = true
}

resource "aws_kms_alias" "state" {
  name          = "alias/${var.name}-state"
  target_key_id = aws_kms_key.state.id
}

resource "aws_s3_bucket" "state" {
  bucket        = "${var.name}-tfstate-${data.aws_caller_identity.me.account_id}"
  force_destroy = true # make nuke має прибирати все, версії теж
}

resource "aws_s3_bucket_versioning" "state" {
  bucket = aws_s3_bucket.state.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.state.arn
    }
    bucket_key_enabled = true
  }
}

resource "aws_s3_bucket_public_access_block" "state" {
  bucket                  = aws_s3_bucket.state.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Бюджет: денний ліміт і SNS
resource "aws_sns_topic" "budget" {
  name = "${var.name}-budget"
}

data "aws_iam_policy_document" "budget_topic" {
  statement {
    sid       = "AllowBudgetsPublish"
    actions   = ["sns:Publish"]
    resources = [aws_sns_topic.budget.arn]
    principals {
      type        = "Service"
      identifiers = ["budgets.amazonaws.com"]
    }
  }
}

resource "aws_sns_topic_policy" "budget" {
  arn    = aws_sns_topic.budget.arn
  policy = data.aws_iam_policy_document.budget_topic.json
}

resource "aws_sns_topic_subscription" "email" {
  count     = var.budget_email == "" ? 0 : 1
  topic_arn = aws_sns_topic.budget.arn
  protocol  = "email"
  endpoint  = var.budget_email
}

resource "aws_budgets_budget" "daily" {
  name         = "${var.name}-daily"
  budget_type  = "COST"
  limit_amount = tostring(var.budget_daily_usd)
  limit_unit   = "USD"
  time_unit    = "DAILY"

  notification {
    comparison_operator       = "GREATER_THAN"
    threshold                 = 80
    threshold_type            = "PERCENTAGE"
    notification_type         = "ACTUAL"
    subscriber_sns_topic_arns = [aws_sns_topic.budget.arn]
  }

  notification {
    comparison_operator       = "GREATER_THAN"
    threshold                 = 100
    threshold_type            = "PERCENTAGE"
    notification_type         = "ACTUAL" # DAILY-бюджет не підтримує FORECASTED
    subscriber_sns_topic_arns = [aws_sns_topic.budget.arn]
  }

  depends_on = [aws_sns_topic_policy.budget]
}

output "state_bucket" {
  value = aws_s3_bucket.state.bucket
}

output "budget_topic_arn" {
  value = aws_sns_topic.budget.arn
}

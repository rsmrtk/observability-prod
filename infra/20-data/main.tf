terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
  backend "s3" {
    key          = "20-data.tfstate"
    region       = "eu-north-1"
    encrypt      = true
    use_lockfile = true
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

variable "state_bucket" {
  description = "Бакет зі state (передає Makefile)"
  type        = string
}

variable "github_repo" {
  description = "owner/repo, якому дозволено OIDC-роль. ПРИПУЩЕННЯ: репо ще не існує на GitHub"
  type        = string
  default     = "rsmrtk/observability-prod"
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "db_multi_az" {
  description = "Вимкнено: дорого. Вмикається на час вправи failover (exercises/ha)"
  type        = bool
  default     = false
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      Project   = var.name
      Owner     = "me"
      TTL       = "ephemeral"
      ManagedBy = "terraform"
      Stack     = "20-data"
    }
  }
}

data "aws_caller_identity" "me" {}

data "terraform_remote_state" "network" {
  backend = "s3"
  config = {
    bucket = var.state_bucket
    key    = "10-network.tfstate"
    region = var.region
  }
}

locals {
  net        = data.terraform_remote_state.network.outputs
  account_id = data.aws_caller_identity.me.account_id
}

# Єдиний CMK платформи: S3, RDS, секрети. Доступ керується IAM, а не політикою ключа
resource "aws_kms_key" "data" {
  description             = "${var.name} data encryption (CMEK-style)"
  deletion_window_in_days = 7
  enable_key_rotation     = true
}

resource "aws_kms_alias" "data" {
  name          = "alias/${var.name}-data"
  target_key_id = aws_kms_key.data.id
}

# S3: артефакти MLflow, сховище Tempo і Loki, логи Airflow
resource "aws_s3_bucket" "this" {
  for_each      = toset(["mlflow", "telemetry", "airflow"])
  bucket        = "${var.name}-${each.key}-${local.account_id}"
  force_destroy = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "this" {
  for_each = aws_s3_bucket.this
  bucket   = each.value.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.data.arn
    }
    bucket_key_enabled = true
  }
}

resource "aws_s3_bucket_public_access_block" "this" {
  for_each                = aws_s3_bucket.this
  bucket                  = each.value.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_lifecycle_configuration" "telemetry" {
  bucket = aws_s3_bucket.this["telemetry"].id
  rule {
    id     = "expire-telemetry"
    status = "Enabled"
    filter {}
    expiration {
      days = 3
    }
  }
}

# ECR для образів демо-сервісу
resource "aws_ecr_repository" "demo" {
  name                 = "${var.name}/demo-api"
  image_tag_mutability = "IMMUTABLE"
  force_delete         = true

  encryption_configuration {
    encryption_type = "KMS"
    kms_key         = aws_kms_key.data.arn
  }

  image_scanning_configuration {
    scan_on_push = true
  }
}

resource "aws_ecr_lifecycle_policy" "demo" {
  repository = aws_ecr_repository.demo.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "keep last 15"
      selection    = { tagStatus = "any", countType = "imageCountMoreThan", countNumber = 15 }
      action       = { type = "expire" }
    }]
  })
}

# RDS PostgreSQL (pgvector доступний як extension)
resource "aws_db_subnet_group" "this" {
  name       = var.name
  subnet_ids = local.net.private_subnets
}

resource "aws_security_group" "rds" {
  name        = "${var.name}-rds"
  description = "Postgres from bastion and cluster nodes"
  vpc_id      = local.net.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "rds_from_bastion" {
  security_group_id            = aws_security_group.rds.id
  referenced_security_group_id = local.net.bastion_sg_id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_db_instance" "this" {
  identifier     = var.name
  engine         = "postgres"
  engine_version = "17"
  instance_class = var.db_instance_class

  allocated_storage = 20
  storage_type      = "gp3"
  storage_encrypted = true
  kms_key_id        = aws_kms_key.data.arn

  db_name  = "postgres"
  username = "pgadmin"
  # Пароль генерує RDS і кладе в Secrets Manager під нашим CMK. У state його немає
  manage_master_user_password   = true
  master_user_secret_kms_key_id = aws_kms_key.data.arn

  multi_az               = var.db_multi_az
  db_subnet_group_name   = aws_db_subnet_group.this.name
  vpc_security_group_ids = [aws_security_group.rds.id]
  publicly_accessible    = false

  backup_retention_period      = 1
  performance_insights_enabled = false
  deletion_protection          = false
  skip_final_snapshot          = true
  apply_immediately            = true
  auto_minor_version_upgrade   = true
}

# GitHub Actions OIDC: без статичних ключів
resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

data "aws_iam_policy_document" "github_assume" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringLike"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repo}:ref:refs/heads/main"]
    }
  }
}

data "aws_iam_policy_document" "github_ecr" {
  statement {
    actions   = ["ecr:GetAuthorizationToken"]
    resources = ["*"]
  }
  statement {
    actions = [
      "ecr:BatchCheckLayerAvailability", "ecr:CompleteLayerUpload", "ecr:InitiateLayerUpload",
      "ecr:PutImage", "ecr:UploadLayerPart", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer",
    ]
    resources = [aws_ecr_repository.demo.arn]
  }
  statement {
    actions   = ["kms:GenerateDataKey", "kms:Decrypt"]
    resources = [aws_kms_key.data.arn]
  }
}

resource "aws_iam_role" "github" {
  name               = "${var.name}-github-ci"
  assume_role_policy = data.aws_iam_policy_document.github_assume.json
}

resource "aws_iam_role_policy" "github_ecr" {
  name   = "ecr-push"
  role   = aws_iam_role.github.id
  policy = data.aws_iam_policy_document.github_ecr.json
}

output "kms_key_arn" {
  value = aws_kms_key.data.arn
}

output "buckets" {
  value = { for k, b in aws_s3_bucket.this : k => b.bucket }
}

output "bucket_arns" {
  value = { for k, b in aws_s3_bucket.this : k => b.arn }
}

output "ecr_repository_url" {
  value = aws_ecr_repository.demo.repository_url
}

output "rds_endpoint" {
  value = aws_db_instance.this.address
}

output "rds_sg_id" {
  value = aws_security_group.rds.id
}

output "rds_secret_arn" {
  value = aws_db_instance.this.master_user_secret[0].secret_arn
}

output "github_role_arn" {
  value = aws_iam_role.github.arn
}

# Образ MLflow з psycopg2 і boto3 (офіційний образ без драйвера Postgres)
resource "aws_ecr_repository" "mlflow" {
  name                 = "${var.name}/mlflow"
  image_tag_mutability = "MUTABLE"
  force_delete         = true

  encryption_configuration {
    encryption_type = "KMS"
    kms_key         = aws_kms_key.data.arn
  }
}

output "ecr_mlflow_url" {
  value = aws_ecr_repository.mlflow.repository_url
}

terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
  backend "s3" {
    key          = "30-cluster.tfstate"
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
  type = string
}

variable "k8s_version" {
  type    = string
  default = "1.34"
}

variable "admin_cidr" {
  description = "Звідки дозволено публічний API (Makefile підставляє твій IP)"
  type        = string
  validation {
    condition     = can(cidrhost(var.admin_cidr, 0)) && var.admin_cidr != "0.0.0.0/0"
    error_message = "admin_cidr має бути валідним CIDR і не 0.0.0.0/0."
  }
}

variable "node_instance_types" {
  description = "SCP: лише Free Tier. m7i-flex.large = 2 vCPU / 8 GiB, підтримує spot"
  type        = list(string)
  default     = ["m7i-flex.large"]
}

variable "node_capacity_type" {
  type    = string
  default = "SPOT"
}

variable "node_min" {
  type    = number
  default = 2
}

variable "node_desired" {
  type    = number
  default = 3
}

variable "node_max" {
  type    = number
  default = 4
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      Project   = var.name
      Owner     = "me"
      TTL       = "ephemeral"
      ManagedBy = "terraform"
      Stack     = "30-cluster"
    }
  }
}

data "terraform_remote_state" "network" {
  backend = "s3"
  config = {
    bucket = var.state_bucket
    key    = "10-network.tfstate"
    region = var.region
  }
}

data "terraform_remote_state" "data" {
  backend = "s3"
  config = {
    bucket = var.state_bucket
    key    = "20-data.tfstate"
    region = var.region
  }
}

locals {
  net  = data.terraform_remote_state.network.outputs
  data = data.terraform_remote_state.data.outputs
}

# Ролі для подів через EKS Pod Identity (trust = pods.eks.amazonaws.com).
# Кожна роль має мінімум прав, прив'язана до одного namespace/serviceaccount
data "aws_iam_policy_document" "pod_identity_assume" {
  statement {
    actions = ["sts:AssumeRole", "sts:TagSession"]
    principals {
      type        = "Service"
      identifiers = ["pods.eks.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "kms_use" {
  statement {
    actions   = ["kms:Decrypt", "kms:GenerateDataKey", "kms:DescribeKey"]
    resources = [local.data.kms_key_arn]
  }
}

data "aws_iam_policy_document" "bucket_rw" {
  for_each = { mlflow = "mlflow", telemetry = "telemetry", airflow = "airflow" }
  statement {
    actions   = ["s3:ListBucket", "s3:GetBucketLocation"]
    resources = [local.data.bucket_arns[each.value]]
  }
  statement {
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload"]
    resources = ["${local.data.bucket_arns[each.value]}/*"]
  }
  statement {
    actions   = ["kms:Decrypt", "kms:GenerateDataKey", "kms:DescribeKey"]
    resources = [local.data.kms_key_arn]
  }
}

data "aws_iam_policy_document" "external_secrets" {
  statement {
    actions   = ["secretsmanager:GetSecretValue", "secretsmanager:DescribeSecret"]
    resources = [local.data.rds_secret_arn]
  }
  statement {
    actions   = ["kms:Decrypt", "kms:DescribeKey"]
    resources = [local.data.kms_key_arn]
  }
}

data "aws_iam_policy_document" "cluster_autoscaler" {
  statement {
    actions = [
      "autoscaling:DescribeAutoScalingGroups", "autoscaling:DescribeAutoScalingInstances",
      "autoscaling:DescribeLaunchConfigurations", "autoscaling:DescribeScalingActivities",
      "autoscaling:DescribeTags", "ec2:DescribeImages", "ec2:DescribeInstanceTypes",
      "ec2:DescribeLaunchTemplateVersions", "ec2:GetInstanceTypesFromInstanceRequirements",
      "eks:DescribeNodegroup",
    ]
    resources = ["*"]
  }
  statement {
    actions   = ["autoscaling:SetDesiredCapacity", "autoscaling:TerminateInstanceInAutoScalingGroup"]
    resources = ["*"]
    condition {
      test     = "StringEquals"
      variable = "aws:ResourceTag/k8s.io/cluster-autoscaler/${var.name}"
      values   = ["owned"]
    }
  }
}

locals {
  pod_roles = {
    lbc = {
      namespace = "kube-system", sa = "aws-load-balancer-controller"
      policy    = file("${path.module}/policies/lbc.json")
    }
    ebs-csi = {
      namespace = "kube-system", sa = "ebs-csi-controller-sa"
      policy = jsonencode({
        Version = "2012-10-17"
        Statement = [
          {
            Effect = "Allow"
            Action = [
              "ec2:CreateSnapshot", "ec2:AttachVolume", "ec2:DetachVolume", "ec2:ModifyVolume",
              "ec2:DescribeAvailabilityZones", "ec2:DescribeInstances", "ec2:DescribeSnapshots",
              "ec2:DescribeTags", "ec2:DescribeVolumes", "ec2:DescribeVolumesModifications",
              "ec2:CreateVolume", "ec2:DeleteVolume", "ec2:DeleteSnapshot", "ec2:CreateTags",
            ]
            Resource = "*"
          },
          {
            Effect   = "Allow"
            Action   = ["kms:CreateGrant", "kms:Decrypt", "kms:DescribeKey", "kms:GenerateDataKeyWithoutPlaintext", "kms:ReEncrypt*"]
            Resource = "*"
          },
        ]
      })
    }
    cluster-autoscaler = {
      namespace = "kube-system", sa = "cluster-autoscaler"
      policy    = data.aws_iam_policy_document.cluster_autoscaler.json
    }
    external-secrets = {
      namespace = "external-secrets", sa = "external-secrets"
      policy    = data.aws_iam_policy_document.external_secrets.json
    }
    mlflow = {
      namespace = "mlflow", sa = "mlflow"
      policy    = data.aws_iam_policy_document.bucket_rw["mlflow"].json
    }
    tempo = {
      namespace = "observability", sa = "tempo"
      policy    = data.aws_iam_policy_document.bucket_rw["telemetry"].json
    }
    loki = {
      namespace = "observability", sa = "loki"
      policy    = data.aws_iam_policy_document.bucket_rw["telemetry"].json
    }
    airflow = {
      namespace = "airflow", sa = "airflow"
      policy    = data.aws_iam_policy_document.bucket_rw["airflow"].json
    }
  }
}

resource "aws_iam_role" "pod" {
  for_each           = local.pod_roles
  name               = "${var.name}-pod-${each.key}"
  assume_role_policy = data.aws_iam_policy_document.pod_identity_assume.json
}

resource "aws_iam_role_policy" "pod" {
  for_each = local.pod_roles
  name     = each.key
  role     = aws_iam_role.pod[each.key].id
  policy   = each.value.policy
}

module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 21.30"

  name               = var.name
  kubernetes_version = var.k8s_version

  vpc_id                   = local.net.vpc_id
  subnet_ids               = local.net.private_subnets
  control_plane_subnet_ids = local.net.private_subnets

  endpoint_private_access      = true
  endpoint_public_access       = true
  endpoint_public_access_cidrs = [var.admin_cidr]

  enable_cluster_creator_admin_permissions = true
  enable_irsa                              = true # для вправи IRSA vs Pod Identity

  kms_key_deletion_window_in_days = 7

  enabled_log_types                      = ["audit", "authenticator"]
  cloudwatch_log_group_retention_in_days = 3

  addons = {
    coredns                = {}
    kube-proxy             = {}
    eks-pod-identity-agent = { before_compute = true }
    vpc-cni = {
      before_compute = true
      configuration_values = jsonencode({
        enableNetworkPolicy = "true"
      })
    }
    metrics-server = {}
    aws-ebs-csi-driver = {
      pod_identity_association = [{
        role_arn        = aws_iam_role.pod["ebs-csi"].arn
        service_account = "ebs-csi-controller-sa"
      }]
    }
  }

  eks_managed_node_groups = {
    main = {
      ami_type       = "AL2023_x86_64_STANDARD"
      instance_types = var.node_instance_types
      capacity_type  = var.node_capacity_type

      min_size     = var.node_min
      max_size     = var.node_max
      desired_size = var.node_desired

      # Автоскейлер керує desired_size, Terraform не повинен її відкочувати
      # (поле задається лише при створенні)

      metadata_options = {
        http_endpoint               = "enabled"
        http_tokens                 = "required"
        http_put_response_hop_limit = 1
      }

      block_device_mappings = {
        xvda = {
          device_name = "/dev/xvda"
          ebs = {
            volume_size = 40
            volume_type = "gp3"
            encrypted   = true
          }
        }
      }
    }
  }
}

# Pod Identity: прив'язка SA → роль
resource "aws_eks_pod_identity_association" "this" {
  for_each = { for k, v in local.pod_roles : k => v if k != "ebs-csi" }

  cluster_name    = module.eks.cluster_name
  namespace       = each.value.namespace
  service_account = each.value.sa
  role_arn        = aws_iam_role.pod[each.key].arn
}

# Поди з вузлів ходять у RDS
resource "aws_vpc_security_group_ingress_rule" "rds_from_nodes" {
  security_group_id            = local.data.rds_sg_id
  referenced_security_group_id = module.eks.node_security_group_id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

# Бастіон адмініструє кластер із середини VPC (приватний ендпоінт)
resource "aws_vpc_security_group_ingress_rule" "api_from_bastion" {
  security_group_id            = module.eks.cluster_security_group_id
  referenced_security_group_id = local.net.bastion_sg_id
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

output "cluster_name" {
  value = module.eks.cluster_name
}

output "cluster_endpoint" {
  value = module.eks.cluster_endpoint
}

output "node_security_group_id" {
  value = module.eks.node_security_group_id
}

output "oidc_provider_arn" {
  value = module.eks.oidc_provider_arn
}

output "pod_role_arns" {
  value = { for k, r in aws_iam_role.pod : k => r.arn }
}

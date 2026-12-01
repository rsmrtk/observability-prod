terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
  backend "s3" {
    key          = "40-patroni.tfstate"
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

variable "ssm_bucket" {
  description = "Бакет для файлів Ansible-з'єднання через SSM"
  type        = string
}

provider "aws" {
  region = var.region
  default_tags {
    tags = {
      Project   = var.name
      Owner     = "me"
      TTL       = "ephemeral"
      ManagedBy = "terraform"
      Stack     = "40-patroni"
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
  net = data.terraform_remote_state.network.outputs
  # db1/db2 тримають Postgres+Patroni+etcd; mon1 третій член etcd (кворум) і HAProxy
  nodes = {
    db1  = { type = "t3.small", subnet = 0, group = "db" }
    db2  = { type = "t3.small", subnet = 1, group = "db" }
    mon1 = { type = "t3.micro", subnet = 0, group = "monitoring" }
  }
}

data "aws_ssm_parameter" "ubuntu" {
  name = "/aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id"
}

data "aws_iam_policy_document" "ec2_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "ssm_bucket" {
  statement {
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:ListBucket", "s3:GetBucketLocation"]
    resources = ["arn:aws:s3:::${var.ssm_bucket}", "arn:aws:s3:::${var.ssm_bucket}/*"]
  }
  statement {
    actions   = ["kms:Decrypt", "kms:GenerateDataKey"]
    resources = [data.terraform_remote_state.data.outputs.kms_key_arn]
  }
}

resource "aws_iam_role" "node" {
  name               = "${var.name}-patroni-node"
  assume_role_policy = data.aws_iam_policy_document.ec2_assume.json
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.node.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_role_policy" "ssm_bucket" {
  name   = "ansible-ssm-bucket"
  role   = aws_iam_role.node.id
  policy = data.aws_iam_policy_document.ssm_bucket.json
}

resource "aws_iam_instance_profile" "node" {
  name = "${var.name}-patroni-node"
  role = aws_iam_role.node.name
}

resource "aws_security_group" "nodes" {
  name        = "${var.name}-patroni"
  description = "Patroni/etcd/HAProxy within the group; VPC clients on 5000/5001"
  vpc_id      = local.net.vpc_id
}

resource "aws_vpc_security_group_ingress_rule" "self" {
  security_group_id            = aws_security_group.nodes.id
  referenced_security_group_id = aws_security_group.nodes.id
  ip_protocol                  = "-1"
}

resource "aws_vpc_security_group_ingress_rule" "vpc_haproxy" {
  for_each          = toset(["5000", "5001", "8405"])
  security_group_id = aws_security_group.nodes.id
  cidr_ipv4         = local.net.vpc_cidr
  ip_protocol       = "tcp"
  from_port         = tonumber(each.key)
  to_port           = tonumber(each.key)
}

resource "aws_vpc_security_group_egress_rule" "all" {
  security_group_id = aws_security_group.nodes.id
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

resource "aws_instance" "node" {
  for_each = local.nodes

  ami                         = data.aws_ssm_parameter.ubuntu.value
  instance_type               = each.value.type
  subnet_id                   = local.net.private_subnets[each.value.subnet]
  vpc_security_group_ids      = [aws_security_group.nodes.id]
  iam_instance_profile        = aws_iam_instance_profile.node.name
  associate_public_ip_address = false

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    encrypted   = true
    volume_size = 20
    volume_type = "gp3"
  }

  tags = { Name = "${var.name}-${each.key}", Role = each.value.group, Node = each.key }

  lifecycle {
    ignore_changes = [ami]
  }
}

output "nodes" {
  value = { for k, i in aws_instance.node : k => { id = i.id, ip = i.private_ip, group = local.nodes[k].group } }
}

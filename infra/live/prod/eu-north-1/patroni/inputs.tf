data "aws_ssm_parameter" "in" {
  for_each = toset(["network/vpc_cidr", "network/vpc_id", "network/private_subnets", "data/kms_key_arn", "data/bucket_name_airflow"])
  name     = "${local.ssm_prefix}/${each.key}"
}

locals {
  in              = { for k, p in data.aws_ssm_parameter.in : k => p.value }
  private_subnets = split(",", local.in["network/private_subnets"])
  ssm_bucket      = local.in["data/bucket_name_airflow"]
}

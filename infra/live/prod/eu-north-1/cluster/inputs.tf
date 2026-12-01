data "aws_ssm_parameter" "in" {
  for_each = toset([
    "network/vpc_id", "network/private_subnets", "network/bastion_sg_id",
    "data/kms_key_arn", "data/rds_secret_arn", "data/rds_sg_id",
    "data/bucket_arn_mlflow", "data/bucket_arn_telemetry", "data/bucket_arn_airflow",
  ])
  name = "${local.ssm_prefix}/${each.key}"
}

locals {
  in              = { for k, p in data.aws_ssm_parameter.in : k => p.value }
  private_subnets = split(",", local.in["network/private_subnets"])
}

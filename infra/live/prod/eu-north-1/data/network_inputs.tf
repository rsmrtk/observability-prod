# Входи від шару network через Parameter Store (data-джерела, без remote_state)
data "aws_ssm_parameter" "net" {
  for_each = toset(["vpc_id", "private_subnets", "bastion_sg_id"])
  name     = "${local.ssm_prefix}/network/${each.key}"
}

data "aws_caller_identity" "me" {}

locals {
  vpc_id          = data.aws_ssm_parameter.net["vpc_id"].value
  private_subnets = split(",", data.aws_ssm_parameter.net["private_subnets"].value)
  bastion_sg_id   = data.aws_ssm_parameter.net["bastion_sg_id"].value
  account_id      = data.aws_caller_identity.me.account_id
}

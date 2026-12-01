# Шар публікує свої outputs у Parameter Store. Верхні шари читають їх data-джерелами,
# а не ланцюжками terraform_remote_state.
locals {
  published = {
    "network/vpc_id"               = module.vpc.vpc_id
    "network/vpc_cidr"             = var.vpc_cidr
    "network/private_subnets"      = join(",", module.vpc.private_subnets)
    "network/public_subnets"       = join(",", module.vpc.public_subnets)
    "network/private_route_tables" = join(",", module.vpc.private_route_table_ids)
    "network/bastion_instance_id"  = module.bastion.instance_id
    "network/bastion_sg_id"        = module.bastion.security_group_id
  }
}

resource "aws_ssm_parameter" "published" {
  for_each = local.published
  name     = "${local.ssm_prefix}/${each.key}"
  type     = "String"
  value    = each.value
}

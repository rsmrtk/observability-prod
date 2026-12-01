# Вузли ходять у RDS; bastion адмініструє кластер із середини VPC
resource "aws_vpc_security_group_ingress_rule" "rds_from_nodes" {
  security_group_id            = local.in["data/rds_sg_id"]
  referenced_security_group_id = module.eks.node_security_group_id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
}

resource "aws_vpc_security_group_ingress_rule" "api_from_bastion" {
  security_group_id            = module.eks.cluster_security_group_id
  referenced_security_group_id = local.in["network/bastion_sg_id"]
  ip_protocol                  = "tcp"
  from_port                    = 443
  to_port                      = 443
}

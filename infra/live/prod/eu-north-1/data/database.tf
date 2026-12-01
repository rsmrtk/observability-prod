module "postgres" {
  source = "../../../../modules/postgres-rds"

  identifier          = var.name
  vpc_id              = local.vpc_id
  subnet_ids          = local.private_subnets
  kms_key_arn         = aws_kms_key.data.arn
  allowed_sg_ids      = [local.bastion_sg_id]
  instance_class      = var.db_instance_class
  multi_az            = var.db_multi_az
  deletion_protection = var.db_deletion_protection
}

module "bastion" {
  source = "../../../../modules/bastion-ssm"

  name          = var.name
  vpc_id        = module.vpc.vpc_id
  subnet_id     = module.vpc.private_subnets[0]
  instance_type = var.bastion_instance_type
}

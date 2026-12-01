locals {
  ssm_prefix = "/${var.name}"
  tags = {
    Project   = var.name
    Owner     = "me"
    Env       = "prod"
    Stack     = "network"
    ManagedBy = "terraform"
    TTL       = "ephemeral"
  }
}

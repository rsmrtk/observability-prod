locals {
  ssm_prefix = "/${var.name}"
  tags = {
    Project   = var.name
    Owner     = "me"
    Env       = "prod"
    Stack     = "patroni"
    ManagedBy = "terraform"
    TTL       = "ephemeral"
  }
}

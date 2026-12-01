locals {
  ssm_prefix = "/${var.name}"
  tags = {
    Project   = var.name
    Owner     = "me"
    Env       = "prod"
    Stack     = "data"
    ManagedBy = "terraform"
    TTL       = "ephemeral"
  }
}

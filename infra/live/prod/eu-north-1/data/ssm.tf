locals {
  published = merge(
    {
      "data/kms_key_arn"    = aws_kms_key.data.arn
      "data/rds_endpoint"   = module.postgres.endpoint
      "data/rds_secret_arn" = module.postgres.secret_arn
      "data/rds_sg_id"      = module.postgres.security_group_id
      "data/ecr_demo_url"   = aws_ecr_repository.demo.repository_url
      "data/ecr_mlflow_url" = aws_ecr_repository.mlflow.repository_url
      "data/github_role"    = module.github_ci.role_arn
    },
    { for k, b in module.bucket : "data/bucket_arn_${k}" => b.arn },
    { for k, b in module.bucket : "data/bucket_name_${k}" => b.name },
  )
}

resource "aws_ssm_parameter" "published" {
  for_each = local.published
  name     = "${local.ssm_prefix}/${each.key}"
  type     = "String"
  value    = each.value
}

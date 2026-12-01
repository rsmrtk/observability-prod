module "bucket" {
  source   = "../../../../modules/encrypted-bucket"
  for_each = { mlflow = 0, telemetry = 3, airflow = 0 }

  bucket        = "${var.name}-${each.key}-${local.account_id}"
  kms_key_arn   = aws_kms_key.data.arn
  expire_days   = each.value
  force_destroy = var.force_destroy_buckets
}

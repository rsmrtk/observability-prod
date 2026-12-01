# Єдиний CMK платформи (CMEK-підхід): S3, RDS, секрети, ECR
resource "aws_kms_key" "data" {
  description             = "${var.name} data encryption (CMEK-style)"
  deletion_window_in_days = 7
  enable_key_rotation     = true
}

resource "aws_kms_alias" "data" {
  name          = "alias/${var.name}-data"
  target_key_id = aws_kms_key.data.id
}

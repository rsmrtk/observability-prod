mock_provider "aws" {}

variables {
  bucket      = "test-bucket"
  kms_key_arn = "arn:aws:kms:eu-north-1:111111111111:key/abc"
}

run "encrypts_with_kms_and_blocks_public" {
  command = plan

  assert {
    condition     = alltrue([for r in aws_s3_bucket_server_side_encryption_configuration.this.rule : alltrue([for d in r.apply_server_side_encryption_by_default : d.sse_algorithm == "aws:kms"])])
    error_message = "бакет має шифруватись KMS"
  }

  assert {
    condition     = aws_s3_bucket_public_access_block.this.block_public_acls && aws_s3_bucket_public_access_block.this.restrict_public_buckets
    error_message = "public access має бути заблокований"
  }
}

run "no_lifecycle_by_default" {
  command = plan

  assert {
    condition     = length(aws_s3_bucket_lifecycle_configuration.this) == 0
    error_message = "lifecycle не потрібен, коли expire_days = 0"
  }
}

run "lifecycle_when_requested" {
  command = plan
  variables {
    expire_days = 3
  }

  assert {
    condition     = length(aws_s3_bucket_lifecycle_configuration.this) == 1
    error_message = "lifecycle має створюватись при expire_days > 0"
  }
}

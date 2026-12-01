# Часткова конфігурація: bucket передається `-backend-config=backend.hcl` (див. Makefile)
terraform {
  backend "s3" {}
}

module "github_ci" {
  source = "../../../../modules/github-oidc-role"

  name        = "${var.name}-github-ci"
  repo        = var.github_repo
  ecr_arns    = [aws_ecr_repository.demo.arn]
  kms_key_arn = aws_kms_key.data.arn
}

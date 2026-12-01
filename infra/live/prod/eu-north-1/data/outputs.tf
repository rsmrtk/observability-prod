output "rds_endpoint" {
  value = module.postgres.endpoint
}

output "ecr_demo_url" {
  value = aws_ecr_repository.demo.repository_url
}

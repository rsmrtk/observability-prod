# Pulumi (Go): двійники Terraform-шарів

Terraform лишається основним способом підйому. Тут той самий код мовою Go для порівняння.

- `ml-namespaces-go`: namespace, квота, LimitRange, default-deny. ЗАСТОСОВАНО на кластері й перевірено (`kubectl -n ml-pulumi get ...`). Двійник: `infra/ml-ns-tf`.
- `aws-go`: VPC, NAT, S3-endpoint, bastion, KMS, S3, ECR. Лише `pulumi preview` (32 ресурси), НЕ застосовано. Двійник: `infra/10-network` і частина `infra/20-data`.

Не покрито Go-версією: EKS, RDS, OIDC GitHub, IAM Pod Identity, Patroni EC2.

Backend локальний (`.state`, у .gitignore), passphrase для стенда: `export PULUMI_CONFIG_PASSPHRASE=prod-sim-local-only`.
Не застосовуй `aws-go` поверх працюючого Terraform: імена й теги збігаються.

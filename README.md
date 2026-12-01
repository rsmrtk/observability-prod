# observability-prod

Навчальний стенд, що симулює прод на AWS (eu-north-1): EKS, OpenTelemetry, GitOps, дані. Мета: ламати й міряти.

## Статус (2026-12-01)

| Шар | Що | Стан |
|---|---|---|
| 1 | Мережа, bastion SSM, RDS, KMS, S3, ECR, OIDC, бюджет | піднято і перевірено |
| 2 | EKS на spot, LBC, autoscaler, ESO, NetworkPolicy, PSS | піднято і перевірено |
| 3 | Argo CD, ApplicationSet, чарт, CI | лише написано, не запускалось |
| 4 | OTel, Tempo, Loki, Prometheus, SLO | лише написано, не запускалось |
| 5 | Airflow, MLflow, Kubeflow, Pulumi, pgvector | не почато |
| 6 | RDS Multi-AZ, Patroni | не почато |

Перевірено живим запуском: state-бакет, VPC, SSM-доступ до bastion без публічного IP, RDS (шифрований, не публічний), OIDC trust, 3 spot-ноди, Pod Identity, ESO синхронізує секрет RDS, default-deny NetworkPolicy блокує egress при відкритому DNS. Terraform validate проходить для всіх чотирьох стеків.

Не перевірено: Argo CD, Rollouts, GitHub Actions, весь шар 4. Манифести пройшли лише синтаксичну перевірку YAML. Шар 4 не встановлено.

## Команди

    make up-infra   # шари 1-2
    make down       # знести все (крім state-бакета) і перевірити, що нічого не лишилось
    make nuke       # те саме + state-бакет і бюджет

## Пастки

- NLB/ALB і томи створює Kubernetes, а не Terraform. Тому `down` спершу запускає `scripts/teardown-k8s.sh`.
- NetworkPolicy у режимі standard діє не одразу на новий под.
- Бюджет DAILY підтримує лише ACTUAL-сповіщення.
- `verify-clean.sh` ще не проганяли після реального `make down`.

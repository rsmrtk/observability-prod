# observability-prod

Навчальний стенд, що симулює прод на AWS (eu-north-1): EKS, OpenTelemetry, GitOps, дані. Мета: ламати й міряти.

## Статус (2026-12-01)

| Шар | Що | Стан |
|---|---|---|
| 1 | Мережа, bastion SSM, RDS, KMS, S3, ECR, OIDC, бюджет | піднято, перевірено |
| 2 | EKS на spot, LBC, autoscaler, ESO, NetworkPolicy, PSS | піднято, перевірено |
| 3 | Helm-чарт demo-api, Rollouts canary, Argo CD | чарт і canary перевірені через Helm; Argo CD встановлено, app-of-apps НЕ запускався (потрібен push у GitHub) |
| 4 | OTel агент і gateway, Tempo, Loki, Prometheus, SLO, burn-rate | піднято, перевірено: FastBurn спрацював за ~4 хв при 30% помилок |
| 5 | Airflow (KubernetesExecutor), MLflow, Kubeflow Pipelines, pgvector | піднято, перевірено: DAG success, run у MLflow з артефактом у S3, KFP-пайплайн logs AUC у MLflow |
| 6 | Patroni+etcd+HAProxy на EC2 через Ansible | піднято: db2 Leader, db1 Replica streaming; RTO ще не мірялось |
| IaC | Pulumi Go: ML-шар застосовано, AWS-мережа лише preview | див. pulumi/README.md |

Не зроблено: GitHub Actions (не запускався), `make up` для шарів 3-6 одною командою, прогін `make down` з `verify-clean.sh`, RDS Multi-AZ вправа, GPU на kind, окремі файли по кожній вправі.
Cache-server Kubeflow вилучено: його cert-approval падає на цьому EKS.

## Команди

    make up-infra   # шари 1-2
    make down       # знести все (крім state-бакета) і перевірити, що нічого не лишилось
    make nuke       # те саме + state-бакет і бюджет

## Пастки

- NLB/ALB і томи створює Kubernetes, а не Terraform. Тому `down` спершу запускає `scripts/teardown-k8s.sh`.
- NetworkPolicy у режимі standard діє не одразу на новий под.
- Бюджет DAILY підтримує лише ACTUAL-сповіщення.
- `verify-clean.sh` ще не проганяли після реального `make down`.

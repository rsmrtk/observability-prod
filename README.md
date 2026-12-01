# observability-prod

Навчальний стенд, що симулює прод на AWS (eu-north-1): EKS, OpenTelemetry, GitOps, дані. Мета: ламати й міряти.

Основний інструмент: **Pulumi (Go)**. Terraform лишається двійником тієї самої архітектури для порівняння.

## Архітектура: шари за життєвим циклом

Кожен шар має свій state/stack. Нижні шари змінюються рідко. Верхні читають outputs нижніх, не навпаки.

| Шар | Pulumi (`pulumi/projects`) | Terraform (`infra/live/prod/eu-north-1`) | Що |
|---|---|---|---|
| 0 | `00-bootstrap` | `infra/bootstrap` | бакет стану, KMS для секретів, бюджет. Створюється раз |
| 1 | `10-network` | `network` | VPC, NAT, S3 endpoint, flow logs, bastion за SSM |
| 2a | `20-data` | `data` | CMK, S3, ECR, RDS, GitHub OIDC. Живе довше за кластер |
| 2b | `30-cluster` | `cluster` | EKS, spot-вузли, addons, Pod Identity |
| 3 | `40-patroni` | `patroni` | 3 EC2 під Patroni+etcd+HAProxy (Ansible через SSM) |
| 4 | `50-apps` | `apps` | namespaces, політики, Helm-аддони, OTel, SLO |

Патерни Pulumi: `ComponentResource` з типізованими Args (`pkg/components`), типізований конфіг із валідацією на старті (`pkg/config`), `StackReference` лише через типізовані обгортки (`pkg/refs`), `Protect` на критичному, `IgnoreChanges` на ami і desiredSize, unit-тести з `pulumi.WithMocks` (`pulumi/tests`).

Патерни Terraform: малі плоскі модулі без вкладених викликів (`infra/modules`), провайдери лише в root, `default_tags`, залежності між шарами через SSM Parameter Store (не `remote_state`), окремі директорії замість workspaces, файли за доменом, `terraform test` для модуля, OPA-політики (`infra/policies`), tflint, trivy, Renovate, нічний drift-detect у CI.

## Статус (2026-12-01)

Працює зараз на AWS: СТАРИЙ стенд (Terraform, стара структура). Pulumi-стенд ще не піднято: його ресурси мають ті самі імена (RDS, EKS, ECR, GitHub OIDC), тому спершу треба знести старий.

| Що | Стан |
|---|---|
| Pulumi: збірка, `go vet`, 9 unit-тестів (mocks) | пройдено |
| Pulumi `00-bootstrap` на живому AWS: бакет стану, KMS, бюджет, міграція стану в S3 | виконано (11 ресурсів, стан у S3) |
| Pulumi `10-network`: `preview` | пройдено (28 ресурсів), не застосовано |
| Pulumi `20-data` … `50-apps` (MLflow, Airflow, demo-api, Helm-аддони, OTel) | збираються; ніколи не запускались |
| Образи й Kubeflow (`scripts/images.sh`, `workloads-extra.sh`) | написані; Kubeflow так само ставився на старому стенді вручну |
| Terraform: `validate` усіх коренів і модулів, `terraform test` | пройдено |
| `make up` / `make down` + `verify-clean` на Pulumi | НЕ запускались |
| GitHub Actions | написані, не запускались |

Перехід: `make tf-down` не працює зі старим кодом, тому знесення старого стенду робиться з git (`git worktree add /tmp/old-stand fdcb16c && cd /tmp/old-stand && make down`), далі `make up`.

## Команди

    make pulumi-bootstrap   # раз: бакет стану Pulumi + KMS + бюджет
    make up                 # мережа, дані, EKS, Patroni EC2, аддони (Pulumi)
    make patroni            # налаштувати Patroni через Ansible
    make down               # знести все і перевірити, що нічого не лишилось
    make test               # go vet + unit-тести
    make tf-lint tf-test    # Terraform: validate і terraform test

## Пастки

- NLB/ALB і томи створює Kubernetes, а не IaC. `down` спершу запускає `scripts/teardown-k8s.sh`.
- Не застосовуй Pulumi й Terraform одночасно: імена й теги збігаються.
- NetworkPolicy у режимі standard діє не одразу на новий под.
- Бюджет DAILY підтримує лише ACTUAL-сповіщення.
- Docker Hub з деяких мереж віддає чужий TLS-сертифікат: образи беремо з `public.ecr.aws`.
- SQLAlchemy 2.1 ламає MLflow 3.5.1: у `app/mlflow/Dockerfile` запінено `<2.1`.
- `pulumi.sh` для `20-data` і далі потребує піднятих нижніх шарів (StackReference).

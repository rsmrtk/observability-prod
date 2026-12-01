# K8s, мережа, Terraform, IAM, GitOps, інциденти: вправи

Формат кожної: зламати, команда, очікуємо, виміряти, пояснити на співбесіді.

## K8s
- DNS і ndots: у поді з `dnsConfig.options ndots:5` порівняти кількість запитів на `curl api.example.com` (`tcpdump -i any port 53`). Пояснити search-домени і чому `.` наприкінці економить запити.
- Завислий finalizer: `kubectl patch ns demo-dev -p '{"metadata":{"finalizers":["x"]}}' --type=merge`, видалити ns, розібрати Terminating.
- Pending через taint: `kubectl taint nodes --all dedicated=x:NoSchedule`, створити под, прочитати `describe` events.
- Зламаний CNI: зменшити `WARM_IP_TARGET` і створити багато подів, побачити вичерпання IP підмережі.
- Eviction: под, що їсть пам'ять вище `limits`; порівняти OOMKilled (cgroup) і eviction (kubelet) в `describe`.
- NetworkPolicy standard mode: новий под перші секунди без політики (бачили на цьому стенді). Порівняти з `NETWORK_POLICY_ENFORCING_MODE=strict`.

## Мережа
- MTU-blackhole: з bastion `ping -M do -s 1472` до RDS, потім зменшувати розмір, знайти PMTU.
- Health-check ALB: змінити `healthcheck-path` на неіснуючий, спостерігати target `unhealthy` і 503.
- NAT vs endpoint: `enable_ecr_endpoints=true` у `infra/10-network`, порівняти трафік через NAT у flow logs і вартість (NAT $0.045/год + $/ГБ проти endpoint ~$0.04/год на AZ).
- TLS handshake: `openssl s_client -connect` на ALB, `tcpdump` від SYN до Finished.

## Terraform
- Розбити state: `terraform state mv` ресурсу між стеками 10 і 20, потім перевірити, що plan порожній.
- `moved`: перейменувати модуль, додати `moved`, переконатися, що plan не знищує ресурс.
- Drift: змінити тег руками в консолі, `terraform plan`, пояснити refresh.
- Import: видалити з state `aws_ecr_repository.demo`, повернути `terraform import`.
- Безпечний destroy: `terraform plan -destroy` стеку 30 і перевірка blast radius; чому спочатку `teardown-k8s.sh`.

## IAM
- Policy simulator: `aws iam simulate-principal-policy` для `prod-sim-pod-mlflow` проти `s3:GetObject` на чужому бакеті (має бути deny).
- OIDC: прочитати trust-політику `prod-sim-github-ci`, змінити `sub` на `repo:*` і пояснити ризик.
- PassRole: дати ролі `iam:PassRole` на `*` та `ec2:RunInstances`, показати ескалацію до адмін-ролі, потім виправити resource-ом.

## GitOps
- Drift: `kubectl edit` replicas у demo-prod, спостерігати selfHeal. Вимкнути selfHeal і порівняти.
- Rollback: зламати образ, `argocd app rollback` або revert коміта; пояснити, що правильно: git revert.
- Зламана синхронізація: помилка в Helm values, прочитати `argocd app get`, SyncFailed.
- Секрет у git: закомітити fake-секрет, прибрати з історії (`git filter-repo`), ротувати. Пояснити, чому історія не лікує витік.

## Інциденти (розслідувати через Grafana: трейси, логи, метрики, не kubectl)
- Каскадний збій: `LATENCY_MS=3000` на demo-api без таймаутів, дивитись, як росте черга й падає readiness.
- Вичерпання диска: заповнити PVC Loki, розібрати наслідки для запису логів.
- Поганий реліз: образ з `ERROR_RATE=0.3` через canary, подивитись, чи зупиняє canary (Rollouts + аналіз).

Шаблон постмортема: `docs/postmortem-template.md`.

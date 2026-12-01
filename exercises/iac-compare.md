# Terraform проти Pulumi: один шар двома способами

Шар: namespace + ResourceQuota + LimitRange + default-deny NetworkPolicy.
- Pulumi: `pulumi/ml-namespaces` (Python, 5 ресурсів, локальний backend `.state`).
- Terraform: `infra/ml-ns-tf` (HCL, 4 ресурси, локальний state).

Завдання: порівняти за рядками, state, preview/plan, drift, імпорт; змінити квоту в обох; змінити вручну `kubectl edit resourcequota` і подивитись, що покаже `pulumi preview --refresh` та `terraform plan`.
Питання на співбесіді: коли обрати Pulumi (логіка, цикли, тести мовою), коли Terraform (екосистема, стандарт, ревʼю plan).

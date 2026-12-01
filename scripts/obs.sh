#!/usr/bin/env bash
# Шар 4: спостережуваність. Ті самі values, що й в Argo CD apps (gitops/apps),
# тому цей шлях годиться для живої перевірки без GitHub.
set -euo pipefail
cd "$(dirname "$0")/.."

NAME="${NAME:-prod-sim}"
kubectl config use-context "$NAME" >/dev/null
BUCKET="$(cd infra/20-data && terraform output -json buckets | jq -r .telemetry)"

helm repo add open-telemetry https://open-telemetry.github.io/opentelemetry-helm-charts >/dev/null 2>&1 || true
helm repo add grafana https://grafana.github.io/helm-charts >/dev/null 2>&1 || true
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts >/dev/null 2>&1 || true
helm repo update >/dev/null

render() { sed "s/__TELEMETRY_BUCKET__/$BUCKET/g" "$1"; }

echo ">> kube-prometheus-stack 94.3.0"
helm upgrade --install kps prometheus-community/kube-prometheus-stack --version 94.3.0 \
  -n observability --create-namespace -f k8s/values/observability/kube-prometheus-stack.yaml \
  --wait --timeout 10m

echo ">> Tempo 1.24.4"
helm upgrade --install tempo grafana/tempo --version 1.24.4 -n observability \
  -f <(render k8s/values/observability/tempo.yaml) --wait --timeout 5m

echo ">> Loki 7.7.0"
helm upgrade --install loki grafana/loki --version 7.7.0 -n observability \
  -f <(render k8s/values/observability/loki.yaml) --wait --timeout 10m

echo ">> OpenTelemetry Operator 0.130.0"
helm upgrade --install otel-operator open-telemetry/opentelemetry-operator --version 0.130.0 \
  -n observability -f k8s/values/observability/otel-operator.yaml --wait --timeout 5m

kubectl apply -f k8s/manifests/observability/otel-rbac.yaml
echo ">> Колектори і інструментація"
kubectl apply -f otel/gateway.yaml -f otel/agent.yaml -f otel/instrumentation.yaml
kubectl apply -f k8s/manifests/observability/slo-rules.yaml -f k8s/manifests/observability/otel-podmonitor.yaml
echo ">> Готово. Grafana: kubectl -n observability port-forward svc/kps-grafana 3000:80 (пароль: kubectl -n observability get secret kps-grafana -o jsonpath={.data.admin-password} | base64 -d)"

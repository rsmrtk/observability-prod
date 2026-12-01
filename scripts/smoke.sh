#!/usr/bin/env bash
# Наскрізна перевірка живого стенду. Кожен пункт друкує PASS/FAIL з виводом, нічого не вгадує.
set -uo pipefail
kubectl config use-context "${NAME:-prod-sim}" >/dev/null
fail=0
ok()  { echo "PASS  $1"; }
bad() { echo "FAIL  $1: $2"; fail=1; }
pf()  { kubectl -n "$1" port-forward "$2" "$3" >/dev/null 2>&1 & echo $!; }
PIDS=()
trap 'kill "${PIDS[@]}" 2>/dev/null' EXIT

n=$(kubectl get nodes --no-headers | grep -c ' Ready'); [ "$n" -ge 2 ] && ok "вузли Ready: $n" || bad "вузли" "$n"

# demo-api: запис і читання через RDS
P=$(pf demo-dev svc/demo-api 18090:80); PIDS+=("$P"); sleep 4
curl -s -X POST localhost:18090/items/smoke >/dev/null
r=$(curl -s localhost:18090/items); echo "$r" | grep -q smoke && ok "demo-api пише/читає RDS" || bad "demo-api" "${r:0:120}"
for i in $(seq 1 80); do curl -s -o /dev/null localhost:18090/items; done

# Prometheus: spanmetrics від gateway
P=$(pf observability svc/kps-prometheus 19091:9090); PIDS+=("$P"); sleep 25
c=$(curl -s localhost:19091/api/v1/query --data-urlencode 'query=sum(calls_total{service_name="demo-api",span_kind="SPAN_KIND_SERVER"})' | jq -r '.data.result[0].value[1] // "none"')
[ "$c" != "none" ] && awk "BEGIN{exit !($c>0)}" && ok "spanmetrics calls_total=$c" || bad "spanmetrics" "calls_total=$c"
a=$(curl -s localhost:19091/api/v1/rules | jq -r '[.data.groups[].rules[]|select(.name|test("ErrorBudget(Fast|Slow)Burn"))]|length')
[ "$a" = "2" ] && ok "burn-rate алерти завантажені (2)" || bad "алерти" "$a"

# Tempo: трейс demo-api
P=$(pf observability svc/tempo 13201:3200); PIDS+=("$P"); sleep 3
t=$(curl -s 'localhost:13201/api/search?limit=1' | jq -r '.traces[0].rootServiceName // "none"')
[ "$t" = "demo-api" ] && ok "Tempo має трейс demo-api" || bad "Tempo" "$t"

# Loki: логи із trace_id
P=$(pf observability svc/loki 13101:3100); PIDS+=("$P"); sleep 3
l=$(curl -s localhost:13101/loki/api/v1/labels | jq -r '.data|length')
[ "${l:-0}" -gt 0 ] && ok "Loki має лейбли ($l)" || bad "Loki" "порожньо"

# MLflow: run + артефакт у S3
kubectl -n mlflow delete job mlflow-smoke --ignore-not-found >/dev/null
kubectl apply -f k8s/manifests/ml/mlflow-smoke.yaml >/dev/null 2>&1
if kubectl -n mlflow wait --for=condition=complete job/mlflow-smoke --timeout=150s >/dev/null 2>&1; then ok "MLflow: run і артефакт"; else bad "MLflow" "$(kubectl -n mlflow logs job/mlflow-smoke 2>&1 | tail -2)"; fi

# Airflow: DAG
sched=$(kubectl -n airflow get deploy airflow-scheduler -o name)
kubectl -n airflow exec "$sched" -c scheduler -- sh -c 'airflow dags unpause hello_prod_sim >/dev/null 2>&1; airflow dags trigger hello_prod_sim >/dev/null 2>&1' || true
sleep 40
s=$(kubectl -n airflow exec "$sched" -c scheduler -- sh -c 'airflow dags list-runs hello_prod_sim 2>/dev/null | grep -c success')
[ "${s:-0}" -ge 1 ] && ok "Airflow DAG success (окремі поди на завдання)" || bad "Airflow" "success=$s"

# Kubeflow
k=$(kubectl -n kubeflow get deploy ml-pipeline -o jsonpath='{.status.readyReplicas}' 2>/dev/null)
[ "${k:-0}" -ge 1 ] && ok "Kubeflow ml-pipeline Ready" || bad "Kubeflow" "readyReplicas=${k:-0}"

# NetworkPolicy: default-deny блокує egress, DNS проходить
kubectl -n demo-dev delete pod np-smoke --ignore-not-found >/dev/null 2>&1
kubectl -n demo-dev run np-smoke --image=public.ecr.aws/docker/library/busybox:1.37 --restart=Never \
  --overrides='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":1000,"seccompProfile":{"type":"RuntimeDefault"}},"containers":[{"name":"np-smoke","image":"public.ecr.aws/docker/library/busybox:1.37","command":["sleep","120"],"securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}' >/dev/null
kubectl -n demo-dev wait --for=condition=Ready pod/np-smoke --timeout=60s >/dev/null 2>&1; sleep 12
e=$(kubectl -n demo-dev exec np-smoke -- sh -c 'wget -T3 -qO- http://example.com >/dev/null 2>&1 && echo open || echo blocked')
d=$(kubectl -n demo-dev exec np-smoke -- sh -c 'nslookup example.com >/dev/null 2>&1 && echo ok || echo fail')
kubectl -n demo-dev delete pod np-smoke --wait=false >/dev/null 2>&1
[ "$e" = blocked ] && [ "$d" = ok ] && ok "NetworkPolicy: egress blocked, DNS ok" || bad "NetworkPolicy" "egress=$e dns=$d"

exit $fail

#!/usr/bin/env bash
# Перед terraform destroy: прибрати те, що створили контролери, а не Terraform
# (NLB/ALB, EBS-томи з PVC). Інакше VPC не видалиться: ENI балансувальників тримають підмережі.
set -uo pipefail
cd "$(dirname "$0")/.."

NAME="${NAME:-prod-sim}"
REGION="${AWS_REGION:-eu-north-1}"

if aws eks describe-cluster --name "$NAME" --region "$REGION" >/dev/null 2>&1; then
  aws eks update-kubeconfig --region "$REGION" --name "$NAME" --alias "$NAME" >/dev/null 2>&1
  echo ">> Argo CD: прибрати app-of-apps (вимикає самовідновлення), потім Service/Ingress/PVC"
  kubectl -n argocd delete applications.argoproj.io --all --wait=false 2>/dev/null || true
  kubectl -n argocd delete applicationsets.argoproj.io --all --wait=false 2>/dev/null || true
  kubectl scale -n argocd deploy --all --replicas=0 2>/dev/null || true
  kubectl delete ingress -A --all --wait=true --timeout=180s 2>/dev/null || true
  for ns in $(kubectl get svc -A -o jsonpath='{range .items[?(@.spec.type=="LoadBalancer")]}{.metadata.namespace}{"\n"}{end}' 2>/dev/null | sort -u); do
    kubectl -n "$ns" delete svc --field-selector spec.type=LoadBalancer --wait=true --timeout=180s 2>/dev/null || true
  done
  kubectl delete pvc -A --all --wait=true --timeout=180s 2>/dev/null || true
  echo ">> Чекаю, поки контролер видалить балансувальники"
  for _ in $(seq 1 30); do
    n=$(aws elbv2 describe-load-balancers --region "$REGION" \
      --query "length(LoadBalancers[?contains(LoadBalancerName,'k8s-')])" --output text 2>/dev/null || echo 0)
    [ "$n" = "0" ] && break
    sleep 10
  done
fi

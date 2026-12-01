#!/usr/bin/env bash
# Шар 2: аддони кластера. Версії зафіксовані (перевірено helm show chart 2026-12-01).
set -euo pipefail
cd "$(dirname "$0")/.."

NAME="${NAME:-prod-sim}"
REGION="${AWS_REGION:-eu-north-1}"
CTX="$NAME"

LBC_VERSION="3.7.0"
CA_VERSION="9.61.0"
ESO_VERSION="2.15.0"

kubectl config use-context "$CTX" >/dev/null

# Пастки Pod Identity: SA мають існувати з очікуваними іменами, асоціації створені Terraform
helm repo add eks https://aws.github.io/eks-charts >/dev/null 2>&1 || true
helm repo add autoscaler https://kubernetes.github.io/autoscaler >/dev/null 2>&1 || true
helm repo add external-secrets https://charts.external-secrets.io >/dev/null 2>&1 || true
helm repo update >/dev/null

echo ">> gp3 StorageClass за замовчуванням"
kubectl apply -f k8s/base/storageclass-gp3.yaml
kubectl annotate storageclass gp2 storageclass.kubernetes.io/is-default-class- --overwrite >/dev/null 2>&1 || true

echo ">> Namespace-и з Pod Security Standards"
kubectl apply -f k8s/base/namespaces.yaml

VPC_ID="$(cd infra/10-network && terraform output -raw vpc_id)"

echo ">> AWS Load Balancer Controller $LBC_VERSION"
helm upgrade --install aws-load-balancer-controller eks/aws-load-balancer-controller \
  --version "$LBC_VERSION" -n kube-system \
  --set clusterName="$NAME" --set region="$REGION" --set vpcId="$VPC_ID" \
  --set serviceAccount.create=true --set serviceAccount.name=aws-load-balancer-controller \
  --wait --timeout 5m

echo ">> cluster-autoscaler $CA_VERSION"
helm upgrade --install cluster-autoscaler autoscaler/cluster-autoscaler \
  --version "$CA_VERSION" -n kube-system \
  -f k8s/values/cluster-autoscaler.yaml \
  --set autoDiscovery.clusterName="$NAME" --set awsRegion="$REGION" \
  --wait --timeout 5m

echo ">> External Secrets Operator $ESO_VERSION"
helm upgrade --install external-secrets external-secrets/external-secrets \
  --version "$ESO_VERSION" -n external-secrets --create-namespace \
  --set installCRDs=true --set serviceAccount.name=external-secrets \
  --wait --timeout 5m

echo ">> ClusterSecretStore і default-deny NetworkPolicy"
sed "s/__REGION__/$REGION/" k8s/base/clustersecretstore.yaml | kubectl apply -f -
kubectl apply -f k8s/base/networkpolicy-default-deny.yaml

echo ">> Готово"

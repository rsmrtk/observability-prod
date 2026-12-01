#!/usr/bin/env bash
# Збирає й пушить образи в ECR шару даних (після `pulumi up 20-data`, до 50-apps).
# Образи беруться з public.ecr.aws (Docker Hub з деяких мереж віддає чужий TLS-сертифікат).
set -euo pipefail
cd "$(dirname "$0")/.."
REGION="${AWS_REGION:-eu-north-1}"
export PULUMI_BACKEND_URL="${PULUMI_BACKEND_URL:?потрібен PULUMI_BACKEND_URL (його виставляє pulumi.sh)}"
out() { ( cd pulumi/projects/20-data && pulumi stack output "$1" --stack "${STACK:-prod}" ); }
DEMO="$(out ecrDemoUrl)"; MLFLOW="$(out ecrMlflowUrl)"
aws ecr get-login-password --region "$REGION" | docker login --username AWS --password-stdin "${DEMO%%/*}" >/dev/null
push() { # url tag dir
  if aws ecr describe-images --region "$REGION" --repository-name "${1#*/}" --image-ids imageTag="$2" >/dev/null 2>&1; then
    echo "образ $1:$2 вже є"; return
  fi
  docker buildx build --platform linux/amd64 -t "$1:$2" --push "$3"
}
push "$DEMO" v1 app/demo-api
push "$MLFLOW" 3.5.1-r3 app/mlflow

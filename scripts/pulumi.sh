#!/usr/bin/env bash
# Основний шлях: Pulumi (Go). Шари за життєвим циклом, кожен зі своїм стеком.
#   ./scripts/pulumi.sh bootstrap   бакет стану + KMS + бюджет (один раз), міграція стану в S3
#   ./scripts/pulumi.sh up [шар]    підняти все або один шар
#   ./scripts/pulumi.sh down [шар]  знести все (у зворотному порядку) або один шар
#   ./scripts/pulumi.sh preview     preview усіх шарів, що не мають залежностей від непіднятих
set -euo pipefail
cd "$(dirname "$0")/../pulumi"
export AWS_REGION="${AWS_REGION:-eu-north-1}" STACK="${STACK:-prod}" NAME="${NAME:-prod-sim}"
ACCOUNT="$(aws sts get-caller-identity --query Account --output text)"
BUCKET="${NAME}-pulumi-state-${ACCOUNT}"
KMS_PROVIDER="awskms://alias/${NAME}-pulumi?region=${AWS_REGION}"
LAYERS=(10-network 20-data 30-cluster 40-patroni 50-apps)

# Стек bootstrap не має секретів і використовує passphrase-провайдер; решта стеків: KMS (passphrase для них ігнорується)
login_s3() { export PULUMI_BACKEND_URL="s3://${BUCKET}?region=${AWS_REGION}&awssdk=v2" PULUMI_CONFIG_PASSPHRASE="${PULUMI_CONFIG_PASSPHRASE:-prod-sim-local-only}"; }
login_local() { mkdir -p .state; export PULUMI_BACKEND_URL="file://$PWD/.state" PULUMI_CONFIG_PASSPHRASE="${PULUMI_CONFIG_PASSPHRASE:-prod-sim-local-only}"; }

bootstrap() {
  login_local
  ( cd projects/00-bootstrap && pulumi stack select "$STACK" 2>/dev/null || pulumi stack init "$STACK" )
  ( cd projects/00-bootstrap && pulumi up --stack "$STACK" --yes --skip-preview )
  # Міграція стану bootstrap у створений ним бакет (стан стану: курка й яйце розв'язані один раз)
  ( cd projects/00-bootstrap && pulumi stack export --stack "$STACK" --file /tmp/bootstrap-state.json )
  login_s3
  ( cd projects/00-bootstrap && { pulumi stack select "$STACK" 2>/dev/null || pulumi stack init "$STACK"; } \
      && pulumi stack import --stack "$STACK" --file /tmp/bootstrap-state.json )
  rm -f /tmp/bootstrap-state.json
  echo "bootstrap: стан у s3://${BUCKET}"
}

ensure_stack() { # $1 = шар
  ( cd "projects/$1" && { pulumi stack select "$STACK" 2>/dev/null || pulumi stack init "$STACK" --secrets-provider "$KMS_PROVIDER"; } )
}

up_layer() {
  login_s3; ensure_stack "$1"
  if [ "$1" = "30-cluster" ]; then
    IP="$(curl -fsS https://checkip.amazonaws.com | tr -d '\n')"
    ( cd projects/30-cluster && pulumi config set --stack "$STACK" --path cluster.adminCidr "${IP}/32" )
  fi
  ( cd "projects/$1" && pulumi up --stack "$STACK" --yes --skip-preview )
  if [ "$1" = "20-data" ]; then ../scripts/images.sh; fi
  if [ "$1" = "50-apps" ]; then ../scripts/workloads-extra.sh; fi
  if [ "$1" = "30-cluster" ]; then aws eks update-kubeconfig --region "$AWS_REGION" --name "$NAME" --alias "$NAME" >/dev/null; fi
}

down_layer() {
  login_s3
  if [ "$1" = "50-apps" ]; then ../scripts/teardown-k8s.sh || true; fi
  ( cd "projects/$1" && pulumi destroy --stack "$STACK" --yes ) || true
}

case "${1:-}" in
  bootstrap) bootstrap ;;
  up)   if [ -n "${2:-}" ]; then up_layer "$2"; else for l in "${LAYERS[@]}"; do up_layer "$l"; done; fi ;;
  down) if [ -n "${2:-}" ]; then down_layer "$2"; else for ((i=${#LAYERS[@]}-1;i>=0;i--)); do down_layer "${LAYERS[$i]}"; done; fi ;;
  preview) login_local; for l in 00-bootstrap 10-network; do ( cd "projects/$l"; pulumi stack select "$STACK" 2>/dev/null || pulumi stack init "$STACK"; pulumi preview --stack "$STACK" 2>&1 | grep -E 'Resources|to create|error' ); done ;;
  *) sed -n '2,8p' "$0"; exit 1 ;;
esac

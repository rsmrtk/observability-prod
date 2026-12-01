#!/usr/bin/env bash
# Після `pulumi up 50-apps`: Kubeflow Pipelines (kustomize з пакета upstream, не Helm).
# Cache-server не ставимо: його cert-approval падає на EKS, а для стенда він не потрібен.
set -euo pipefail
V=2.18.2
kubectl apply -k "github.com/kubeflow/pipelines/manifests/kustomize/cluster-scoped-resources?ref=$V"
kubectl wait --for condition=established --timeout=60s crd/applications.app.k8s.io
kubectl apply -k "github.com/kubeflow/pipelines/manifests/kustomize/env/platform-agnostic?ref=$V"
kubectl -n kubeflow delete deploy cache-deployer-deployment cache-server --ignore-not-found
kubectl delete mutatingwebhookconfiguration cache-webhook-kubeflow --ignore-not-found

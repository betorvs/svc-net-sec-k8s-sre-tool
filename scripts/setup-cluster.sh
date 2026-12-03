#!/usr/bin/env bash
set -euo pipefail

CLUSTER_NAME="sre-demo"
CALICO_MANIFEST="https://raw.githubusercontent.com/projectcalico/calico/v3.33.1/manifests/calico.yaml"

echo "==> 1. Creating kind cluster (${CLUSTER_NAME}) without default CNI..."
if ! kind get clusters | grep -qx "${CLUSTER_NAME}"; then
  kind create cluster --config deploy/kind-config.yaml
else
  echo "    Cluster ${CLUSTER_NAME} already exists, skipping creation."
fi

echo "==> 2. Installing Calico CNI for NetworkPolicy enforcement..."
kubectl apply -f "${CALICO_MANIFEST}"
kubectl rollout status daemonset/calico-node -n kube-system --timeout=180s
kubectl rollout status deployment/calico-kube-controllers -n kube-system --timeout=180s

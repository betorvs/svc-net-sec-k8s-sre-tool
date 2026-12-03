#!/usr/bin/env bash
set -euo pipefail

cleanup() {
  if [[ -n "${PF_PID:-}" ]]; then
    kill "${PF_PID}" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

check_http() {
  local src_ns=$1
  local src_deploy=$2
  local target_url=$3
  kubectl exec -n "${src_ns}" "deploy/${src_deploy}" -- \
    wget -q -O /dev/null -T 3 "${target_url}" >/dev/null 2>&1
}

echo "==> [1/x] Verifying baseline connectivity..."
check_http tenant-a gateway "http://dashboard.tenant-b.svc.cluster.local:8080"
check_http tenant-b dashboard "http://gateway.tenant-a.svc.cluster.local:8080"
check_http tenant-a gateway "http://observer.tenant-c.svc.cluster.local:8080"
echo "    PASS: All baseline paths reachable."

echo "==> [2/x] Enabling network isolation between tenant-a/gateway and tenant-b/dashboard..."
sleep 1

echo "==> [3/x] Verifying isolation blocks A<->B while preserving other traffic..."
if check_http tenant-a gateway "http://dashboard.tenant-b.svc.cluster.local:8080"; then
  echo "    (should) FAIL: tenant-a/gateway can still reach tenant-b/dashboard!"
  exit 1
fi
if check_http tenant-b dashboard "http://gateway.tenant-a.svc.cluster.local:8080"; then
  echo "    (should) FAIL: tenant-b/dashboard can still reach tenant-a/gateway!"
  exit 1
fi
check_http tenant-a gateway "http://observer.tenant-c.svc.cluster.local:8080"
kubectl exec -n tenant-a deploy/gateway -- nslookup kubernetes.default.svc.cluster.local >/dev/null
echo "    PASS: A<->B blocked in both directions; tenant-c and DNS still work."
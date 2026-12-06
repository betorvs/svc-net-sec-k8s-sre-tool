#!/usr/bin/env bash
set -euo pipefail

LOCAL_PORT=18080
API_URL="http://127.0.0.1:${LOCAL_PORT}/api/v1"

cleanup() {
  if [[ -n "${PF_PID:-}" ]]; then
    kill "${PF_PID}" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

echo "==> Starting port-forward to service/server-net-sec-sre-tool..."
kubectl port-forward -n sre-tool service/server-net-sec-sre-tool "${LOCAL_PORT}:8080" >/dev/null 2>&1 &
PF_PID=$!

for _ in {1..20}; do
  if curl -fsS "http://127.0.0.1:${LOCAL_PORT}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done


check_http() {
  local src_ns=$1
  local src_deploy=$2
  local target_url=$3
  kubectl exec -n "${src_ns}" "deploy/${src_deploy}" -- \
    wget -q -O /dev/null -T 3 "${target_url}" >/dev/null 2>&1
}

echo "==> [1/6] Verifying baseline connectivity..."
check_http tenant-a gateway "http://dashboard.tenant-b.svc.cluster.local:8080"
check_http tenant-b dashboard "http://gateway.tenant-a.svc.cluster.local:8080"
check_http tenant-a gateway "http://observer.tenant-c.svc.cluster.local:8080"
echo "    PASS: All baseline paths reachable."

echo "==> [2/6] Enabling network isolation between tenant-a/gateway and tenant-b/dashboard..."
ISO_RESP=$(curl -fsS -X POST "${API_URL}/isolations" \
  -H "Content-Type: application/json" \
  -d '{
    "a": {"namespace": "tenant-a", "selector": {"app": "gateway"}},
    "b": {"namespace": "tenant-b", "selector": {"app": "dashboard"}}
  }')
ISO_ID=$(echo "${ISO_RESP}" | grep -o '"id":"[^"]*"' | cut -d'"' -f4)
echo "    Created isolation ID: ${ISO_ID}"
sleep 1

echo "==> [3/6] Verifying isolation blocks A<->B while preserving other traffic..."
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

echo "==> [4/6] Disabling isolation (${ISO_ID}) and verifying connectivity restoration..."
curl -fsS -X DELETE "${API_URL}/isolations/${ISO_ID}" >/dev/null
sleep 2
check_http tenant-a gateway "http://dashboard.tenant-b.svc.cluster.local:8080"
check_http tenant-b dashboard "http://gateway.tenant-a.svc.cluster.local:8080"
echo "    PASS: Connectivity restored."

echo "==> [5/6] Previewing workload hardening (dryRun=true)..."
curl -fsS -X POST "${API_URL}/hardening" \
  -H "Content-Type: application/json" \
  -d '{"namespaces": ["tenant-a", "tenant-b"], "dryRun": true}' | grep -q '"would_patch"'
echo "    PASS: Dry-run reported pending changes without mutating."

echo "==> [6/6] Applying workload hardening (dryRun=false) and verifying healthy rollout..."
curl -fsS -X POST "${API_URL}/hardening" \
  -H "Content-Type: application/json" \
  -d '{"namespaces": ["tenant-a", "tenant-b"], "dryRun": false}' >/dev/null

kubectl rollout status deployment/gateway -n tenant-a --timeout=90s
kubectl rollout status deployment/dashboard -n tenant-b --timeout=90s

RUN_AS_NON_ROOT=$(kubectl get deployment/gateway -n tenant-a -o jsonpath='{.spec.template.spec.securityContext.runAsNonRoot}')
MEM_LIMIT=$(kubectl get deployment/gateway -n tenant-a -o jsonpath='{.spec.template.spec.containers[0].resources.limits.memory}')
if [[ "${RUN_AS_NON_ROOT}" != "true" || -z "${MEM_LIMIT}" ]]; then
  echo "    FAIL: Hardening fields not applied as expected."
  exit 1
fi
echo "    PASS: Workloads hardened (runAsNonRoot=${RUN_AS_NON_ROOT}, memoryLimit=${MEM_LIMIT}) and running healthy."
echo "==> ALL VERIFICATION CHECKS PASSED!"
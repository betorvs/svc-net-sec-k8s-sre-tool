# Service for network isolation and security hardening in Kubernetes via rest API for SRE teams

Install [Kind](https://kind.sigs.k8s.io/docs/user/quick-start/) and [Taskfile](https://taskfile.dev/docs/installation)

## Kind and Calico

Install Kind cluster without default CNI and install Calico to guaratee that network policies will work in old versions of Kind <sup>[1](https://github.com/kubernetes-sigs/kind/issues/3705)</sup>.

```bash
task setup
```

### install sample workloads

```bash
task workloads
```

### Deploy it to Local Kind cluster

```bash
task run
```

### Verify it

```bash
task verify
```

Example:
```bash
> task verify
task: [verify] ./scripts/verify.sh
==> Starting port-forward to service/server-net-sec-sre-tool...
==> [1/x] Verifying baseline connectivity...
    PASS: All baseline paths reachable.
==> [2/x] Enabling network isolation between tenant-a/gateway and tenant-b/dashboard...
    Created isolation ID: iso-8f34ea69cebf
==> [3/x] Verifying isolation blocks A<->B while preserving other traffic...
    PASS: A<->B blocked in both directions; tenant-c and DNS still work.
```

## known limitations / what I'd do with more time

- Isolations endpoint uses deterministic IDs: Canonicalize endpoints `a` and `b` by sorting `(namespace + canonicalLabels)` lexicographically before hashing (e.g., first 12 hex chars of SHA-256). If an operator submits `(A, B)` and later submits `(B, A)`, my tool generates the exact same id and avoids duplicate policies.
- Note that because standard Kubernetes `NetworkPolicy` is additive, if a workload *already* has a broad permissive `NetworkPolicy` explicitly allowing traffic from `tenant-b`, adding a standard `NetworkPolicy` cannot override it (doing so would require CNI-specific `CiliumNetworkPolicy` or Calico `GlobalNetworkPolicy` with explicit `Deny` precedence).
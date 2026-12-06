# Service for network isolation and security hardening in Kubernetes via rest API for SRE teams

Required softwares: [Kind](https://kind.sigs.k8s.io/docs/user/quick-start/), [Taskfile](https://taskfile.dev/docs/installation), Docker Desktop or similar, kubectl, helm and go (> 1.27.4).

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
==> [1/6] Verifying baseline connectivity...
    PASS: All baseline paths reachable.
==> [2/6] Enabling network isolation between tenant-a/gateway and tenant-b/dashboard...
    Created isolation ID: iso-8f34ea69cebf
==> [3/6] Verifying isolation blocks A<->B while preserving other traffic...
    PASS: A<->B blocked in both directions; tenant-c and DNS still work.
==> [4/6] Disabling isolation (iso-8f34ea69cebf) and verifying connectivity restoration...
    PASS: Connectivity restored.
==> [5/6] Previewing workload hardening (dryRun=true)...
    PASS: Dry-run reported pending changes without mutating.
==> [6/6] Applying workload hardening (dryRun=false) and verifying healthy rollout...
deployment "gateway" successfully rolled out
Waiting for deployment "dashboard" rollout to finish: 1 old replicas are pending termination...
Waiting for deployment "dashboard" rollout to finish: 1 old replicas are pending termination...
deployment "dashboard" successfully rolled out
    PASS: Workloads hardened (runAsNonRoot=true, memoryLimit=256Mi) and running healthy.
==> ALL VERIFICATION CHECKS PASSED!

```

## known limitations / what I'd do with more time

- I decided to use the REST API to enable SREs to run imperative commands instead of using an asynchronous approach like operators. In the end, it reduced complexity because each request would either work or not. 
- The Isolations endpoint uses deterministic IDs: It canonicalizes endpoints `a` and `b` by sorting `(namespace + canonicalLabels)` lexicographically before hashing (e.g., first 12 hex chars of SHA-256). If an operator submits `(A, B)` and then submits `(B, A)`, my tool generates the exact same `id` and avoids duplicate policies. This makes the isolation endpoint idempotent. 
- Note that because standard Kubernetes `NetworkPolicy` is additive. If a workload *already* has a broad, permissive `NetworkPolicy` explicitly allowing traffic from `tenant-b`, adding a standard `NetworkPolicy` cannot override it. Doing so would require a CNI-specific `CiliumNetworkPolicy` or a Calico `GlobalNetworkPolicy` with explicit `Deny` precedence.
- Deliberate Omissions in Hardener: Avoid forcing `readOnlyRootFilesystem:true` or a hardcoded `runAsUser:1000` by default. Many standard images write to `/tmp`, which breaks without an `emptyDir` volume, or run as a specific non-root image user, like nginx with a UID of `101`, whose file permissions break if overridden. 

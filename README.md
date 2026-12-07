# Service for network isolation and security hardening in Kubernetes via rest API for SRE teams

This is an imperative REST API service created to help SRE teams control any Kubernetes cluster on which it is installed. It should not be exposed to the outside world because authentication and authorization methods are not covered here. Only cluster admins with high privileges can access it by running a port-forward. The objective is to manage security and networking tasks. The primary implementations are network isolation between two namespaces and on-demand container hardening by namespaces. 

Required softwares: [Kind](https://kind.sigs.k8s.io/docs/user/quick-start/), [Taskfile](https://taskfile.dev/docs/installation), Docker Desktop or similar, kubectl, helm and go (> 1.27.4).

## Run it locally

Install the Kind cluster without the default CNI and install Calico to ensure that the network policies work with older versions of Kind <sup>[1](https://github.com/kubernetes-sigs/kind/issues/3705)</sup>.

```bash
task setup
```

### install sample workloads

This will generate and deploy small workloads based on Nginx to serve as examples of our features. 

```bash
task workloads
```

### Deploy it to Local Kind cluster

It will build and share a container image with the Kind cluster. It will also generate raw manifests from Helm and install them in the Kind cluster.

```bash
task run
```

### Verify it

Using workload examples, it will run commands to verify that it can connect to the workloads. Then, using our REST API, it will isolate two namespaces and verify that the connection is not happening. It will remove the connection and run a hardening endpoint in the two namespaces to change the security context. To get a full YAML from a pod that will be patched, run `kubectl get pods -n tenant-a -o yaml`. 

```bash
task verify
```

Example of execution:
```bash
> task verify
task: [verify] ./scripts/verify.sh
==> Waiting for server-net-sec-sre-tool rollout...
deployment "server-net-sec-sre-tool" successfully rolled out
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
/$HOME/repositories/github.com/betorvs/svc-net-sec-k8s-sre-tool/scripts/verify.sh: line 8:  4320 Terminated: 15          kubectl port-forward -n sre-tool service/server-net-sec-sre-tool "${LOCAL_PORT}:8080" > "${PF_LOG}" 2>&1


```

## Rest API endpoints curl examples

### Isolate examples

Isolate two namespaces:

```bash
LOCAL_PORT=18080
API_URL="http://127.0.0.1:${LOCAL_PORT}/api/v1"
curl -fsS -X POST "${API_URL}/isolations" \
  -H "Content-Type: application/json" \
  -d '{
    "a": {"namespace": "tenant-a", "selector": {"app": "gateway"}},
    "b": {"namespace": "tenant-b", "selector": {"app": "dashboard"}}
  }'
```

Example of returned JSON:
```json
{
  "id": "iso-8f34ea69cebf",
  "a": {
    "namespace": "tenant-a",
    "selector": {
      "app": "gateway"
    }
  },
  "b": {
    "namespace": "tenant-b",
    "selector": {
      "app": "dashboard"
    }
  },
  "policies": [
    {
      "namespace": "tenant-a",
      "name": "sre-isolate-iso-8f34ea69cebf-a"
    },
    {
      "namespace": "tenant-b",
      "name": "sre-isolate-iso-8f34ea69cebf-b"
    }
  ]
}
```

Remove Isolation:   

```bash
LOCAL_PORT=18080
API_URL="http://127.0.0.1:${LOCAL_PORT}/api/v1"
ISO_ID="iso-8f34ea69cebf"
curl -fsS -X DELETE "${API_URL}/isolations/${ISO_ID}"
```
This command returns a empty body and `204` http code. 

### Hardening example

Running hardening in two namespaces with dry run:  

```bash
LOCAL_PORT=18080
API_URL="http://127.0.0.1:${LOCAL_PORT}/api/v1"
curl -fsS -X POST "${API_URL}/hardening" \
  -H "Content-Type: application/json" \
  -d '{"namespaces": ["tenant-a", "tenant-b"], "dryRun": true}'
```

Example of JSON returned:
```json
{
  "dryRun": true,
  "summary": {
    "inspected": 2,
    "patched": 2,
    "unchanged": 0,
    "skipped": 0
  },
  "results": [
    {
      "namespace": "tenant-a",
      "kind": "Deployment",
      "name": "gateway",
      "status": "would_patch",
      "changes": [
        "pod.securityContext.runAsNonRoot: nil -> true",
        "pod.securityContext.seccompProfile: nil -> RuntimeDefault",
        "container[gateway].securityContext.allowPrivilegeEscalation: nil -> false",
        "container[gateway].securityContext.capabilities.drop: added ALL",
        "container[gateway].resources.requests.cpu: nil -> 50m",
        "container[gateway].resources.limits.cpu: nil -> 250m",
        "container[gateway].resources.requests.memory: nil -> 64Mi",
        "container[gateway].resources.limits.memory: nil -> 256Mi"
      ]
    },
    {
      "namespace": "tenant-b",
      "kind": "Deployment",
      "name": "dashboard",
      "status": "would_patch",
      "changes": [
        "pod.securityContext.runAsNonRoot: nil -> true",
        "pod.securityContext.seccompProfile: nil -> RuntimeDefault",
        "container[dashboard].securityContext.allowPrivilegeEscalation: nil -> false",
        "container[dashboard].securityContext.capabilities.drop: added ALL",
        "container[dashboard].resources.requests.cpu: nil -> 50m",
        "container[dashboard].resources.limits.cpu: nil -> 250m",
        "container[dashboard].resources.requests.memory: nil -> 64Mi",
        "container[dashboard].resources.limits.memory: nil -> 256Mi"
      ]
    }
  ]
}
```

Execution with `dryRun: false`:

```json
{
  "dryRun": false,
  "summary": {
    "inspected": 2,
    "patched": 2,
    "unchanged": 0,
    "skipped": 0
  },
  "results": [
    {
      "namespace": "tenant-a",
      "kind": "Deployment",
      "name": "gateway",
      "status": "patched",
      "changes": [
        "pod.securityContext.runAsNonRoot: nil -> true",
        "pod.securityContext.seccompProfile: nil -> RuntimeDefault",
        "container[gateway].securityContext.allowPrivilegeEscalation: nil -> false",
        "container[gateway].securityContext.capabilities.drop: added ALL",
        "container[gateway].resources.requests.cpu: nil -> 50m",
        "container[gateway].resources.limits.cpu: nil -> 250m",
        "container[gateway].resources.requests.memory: nil -> 64Mi",
        "container[gateway].resources.limits.memory: nil -> 256Mi"
      ]
    },
    {
      "namespace": "tenant-b",
      "kind": "Deployment",
      "name": "dashboard",
      "status": "patched",
      "changes": [
        "pod.securityContext.runAsNonRoot: nil -> true",
        "pod.securityContext.seccompProfile: nil -> RuntimeDefault",
        "container[dashboard].securityContext.allowPrivilegeEscalation: nil -> false",
        "container[dashboard].securityContext.capabilities.drop: added ALL",
        "container[dashboard].resources.requests.cpu: nil -> 50m",
        "container[dashboard].resources.limits.cpu: nil -> 250m",
        "container[dashboard].resources.requests.memory: nil -> 64Mi",
        "container[dashboard].resources.limits.memory: nil -> 256Mi"
      ]
    }
  ]
}
```

Undo hardening

```bash
LOCAL_PORT=18080
API_URL="http://127.0.0.1:${LOCAL_PORT}/api/v1"
curl -fsS -X POST "${API_URL}/hardening/undo" \
  -H "Content-Type: application/json" \
  -d '{"namespaces": ["tenant-a", "tenant-b"], "dryRun": true}'
```

Example of JSON:
```json
{
  "dryRun": true,
  "summary": {
    "inspected": 1,
    "patched": 1,
    "unchanged": 0,
    "skipped": 0
  },
  "results": [
    {
      "namespace": "tenant-d",
      "kind": "Deployment",
      "name": "partial",
      "status": "would_restore",
      "changes": [
        "pod.securityContext: restored to pre-hardening snapshot",
        "container[partial].securityContext: restored to pre-hardening snapshot",
        "container[partial].resources: restored to pre-hardening snapshot",
        "metadata.annotations[net-sec.sre.tool/pre-hardening-snapshot]: removed"
      ]
    }
  ]
}
```

Execution with `dryRun: false`:
```json
{
  "dryRun": false,
  "summary": {
    "inspected": 1,
    "patched": 1,
    "unchanged": 0,
    "skipped": 0
  },
  "results": [
    {
      "namespace": "tenant-d",
      "kind": "Deployment",
      "name": "partial",
      "status": "restored",
      "changes": [
        "pod.securityContext: restored to pre-hardening snapshot",
        "container[partial].securityContext: restored to pre-hardening snapshot",
        "container[partial].resources: restored to pre-hardening snapshot",
        "metadata.annotations[net-sec.sre.tool/pre-hardening-snapshot]: removed"
      ]
    }
  ]
}
```

## Tests 

I decided not to cover all the functions from the beginning because it would take time, and, in my experience, it did not result in a better production application. Instead, I focused on specific functions that should be covered from day one and on different types of code to create examples for the next iterations with this code base. 

For go code linting, I'm using [golangci-lint](https://github.com/golangci/golangci-lint).

Run the tests:

```bash
task lint
task unit
task e2e-tests
```

**Note**: While we did not cover helm checks in Taskfile, they are covered in GitHub Workflows.

## Development

You can use it directly in your terminal by running go run. The following flags are implemented:
```bash
go run cmd/server/main.go -h
Usage of /var/folders/q_/93d2fzdn2mv97dq_c_159tpw0000gn/T/go-build1714293919/b001/exe/main:
  -exclude-namespaces string
    	Add more namespaces to not allow any changes to this list: [kube-system kube-public kube-node-lease local-path-storage calico-system sre-tool]
  -in-cluster
    	Running inside Kubernetes cluster (default true)
  -log-level string
    	log level: info or debug (default "info")
  -pod-cidr string
    	Kubernetes Pod CIDR (default "10.244.0.0/16")
  -port int
    	Port to listen on (default 8080)
  -write-timeout int
    	write timeout for endpoints (default 10)
```

**Note**: Remember to use the parameter `-in-cluster=false` because you are not running inside a Kubernetes cluster.

## known limitations

- `sre-tool` namespace: If you decide to use a different namespace, you should configure the `-exclude-namespaces` flag.
- Disclaimer: I used IA for a couple of tasks, including reviewing requirements, coding, and reviewing English texts. If you find any issues, please let me know so I can improve them.
- I decided to use the REST API so that SREs could run imperative commands instead of taking an asynchronous approach like operators do. Ultimately, this approach reduced complexity compared with operators' asynchronous methods. 
- The Isolations endpoint uses deterministic IDs: It canonicalizes endpoints `a` and `b` by sorting `(namespace + canonicalLabels)` lexicographically before hashing (e.g., first 12 hex chars of SHA-256). If an operator submits `(A, B)` and then submits `(B, A)`, my tool generates the exact same `id` and avoids duplicate policies. This makes the isolation endpoint idempotent. 
- Note that because standard Kubernetes `NetworkPolicy` is additive. If a workload *already* has a broad, permissive `NetworkPolicy` explicitly allowing traffic from `tenant-b`, adding a standard `NetworkPolicy` cannot override it. Doing so would require a CNI-specific `CiliumNetworkPolicy` or a Calico `GlobalNetworkPolicy` with explicit `Deny` precedence.
- IP version limitation: IPv4-only it won't cover IPv6/dual-stack pod CIDRs.
- Deliberate Omissions in Hardener: Avoid forcing `readOnlyRootFilesystem:true` or a hardcoding `runAsUser:1000` by default. Many standard images write to `/tmp`, which breaks without an `emptyDir` volume. Others run as a specific non-root image user like nginx, which has a UID of 101. Overriding its file permissions breaks it. 
- Supported hardened workloads include deployments, statefulsets, and daemonsets. Because pods have many immutable fields, I chose not to patch them.
- The `/metrics` endpoint was added based on [OtelSDK](https://opentelemetry.io/docs/languages/go/getting-started/), but it only covers the basic HTTP metrics. 


## what I'd do with more time

- Expand the test cases to identify potential failure points, then generate a metric based on the number of failures. Use a label to document where failures occur. For example, use a label such as "function: hardener" or something similar.
- Use OtelSDK for traces and logs.
- Add unit tests in internal/isolator and internal/api. 
- Add an option to add `GlobalNetworkPolicy` when network policies are in place.
- Add `dryRun` to the isolator endpoint to show if the target namespace has network policies that could prevent it from working. 
- Test the hardener code in an Admission Webhook instead of an imperative REST API.
- Write a CLI to automate an interaction with this API.
- Write API specs.
- Integrate it with an MCP to control it using Claude or other local AI tools, allowing it to choose requests and limits based on research in the observability stack.
- Add an automated release process to create Helm charts and Docker images based on GitHub releases.
- Add TLS configuration options.
- Add all endpoints to end-to-end tests, such as undo hardening.

## References

Previous projects such as [Dvorah](https://github.com/betorvs/dvorah), [end-to-end tests](https://github.com/betorvs/article-e2e-helm-tests), archived [webserver](https://github.com/betorvs/playbypost). 
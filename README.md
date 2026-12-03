# Service for network isolation and security hardening in Kubernetes via rest API for SRE teams

## Kind and Calico

Install Kind cluster without default CNI and install Calico to guaratee that network policies will work in old versions of Kind <sup>[1](https://github.com/kubernetes-sigs/kind/issues/3705)</sup>.

```bash
./scripts/setup-cluster.sh
```

### install sample workloads

```bash
kubectl apply -f deploy/sample-workloads.yaml
```
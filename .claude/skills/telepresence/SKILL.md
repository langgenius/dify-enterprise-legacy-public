---
name: telepresence
description: Use when running local enterprise service against a Kubernetes Dify cluster through Telepresence, including connect/intercept setup, env export, and daemon recovery.
metadata:
  short-description: Run local enterprise against cluster services via Telepresence
---

# Telepresence

Use this skill when running `server/cmd/enterprise` locally while reusing cluster dependencies (DB, Redis, Dify core, plugin services).

## Prerequisites

- `kubectl` can access the target cluster/context.
- `telepresence version` works.
- Workload exists: `telepresence list --namespace "$NS"` shows `dify-enterprise` (set `NS` to your namespace).

## Quick start

```bash
export NS=default
telepresence connect --namespace "$NS" --mapped-namespaces "$NS"
telepresence intercept dify-enterprise --port 8082:8082 --env-file .tp-enterprise.env --env-syntax sh:export

source .tp-enterprise.env
unset KUBERNETES_SERVICE_HOST KUBERNETES_SERVICE_PORT KUBERNETES_PORT
export DIFY_ENTERPRISE_FAKE_NID=1

make run WHAT=enterprise
```

After `source .tp-enterprise.env`, the process may still see Kubernetes env vars from the intercept export. **Unset** those variables so the binary does not treat the host as in-cluster (avoids `rest.InClusterConfig()` / service account token reads on the workstation). **`DIFY_ENTERPRISE_FAKE_NID=1`** makes `clusterid.NodeID()` return a stable fake id instead of reading host DMI (`/sys/class/dmi/id/product_uuid`), which is appropriate for local runs.

Confirm intercept is live with **Connection checks** below before relying on traffic to your local process.

## Connection checks

```bash
telepresence status
telepresence list --intercepts
```

Expected:

- `Status: Connected`
- `Traffic Manager: Connected`
- Intercept is `ACTIVE`

## Common recoveries

### traffic manager not found

```bash
telepresence helm install
telepresence connect --namespace "$NS" --mapped-namespaces "$NS"
```

### root daemon socket stuck

```bash
telepresence quit --stop-daemons
sudo pkill -f telepresence || true
sudo rm -f /var/run/telepresence-daemon.socket
telepresence connect --namespace "$NS" --mapped-namespaces "$NS"
```

### intercept unknown flag `--namespace`

- Do not append `--namespace` to `intercept` in affected versions.
- Set namespace in `connect`, or use global form:

```bash
telepresence --namespace "$NS" intercept dify-enterprise --port 8082:8082
```

### startup panic for serviceaccount token path

Same as the post-`source` step in Quick start: clear in-cluster env vars and set `DIFY_ENTERPRISE_FAKE_NID=1` before starting the process.

```bash
unset KUBERNETES_SERVICE_HOST KUBERNETES_SERVICE_PORT KUBERNETES_PORT
export DIFY_ENTERPRISE_FAKE_NID=1
```

## Cleanup

```bash
telepresence leave dify-enterprise
telepresence quit
```

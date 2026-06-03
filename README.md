# k8s-secret-reflector

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22-00ADD8.svg)](https://go.dev/)

A Kubernetes controller that automatically mirrors Secrets across namespaces using a simple annotation.

## Problem

Kubernetes Secrets are namespace-scoped. If you have shared TLS certs, registry credentials, or API keys that need to exist in multiple namespaces, you're stuck copying them manually or with scripts.

## Solution

Add one annotation to any Secret:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: my-tls-cert
  namespace: default
  annotations:
    secret-reflector/reflect-to: "app-ns,monitoring,staging"
type: kubernetes.io/tls
data:
  tls.crt: ...
  tls.key: ...
```

The controller automatically creates (and keeps in sync) copies in `app-ns`, `monitoring`, and `staging`.

## How It Works

1. Watches all Secrets across all namespaces
2. When it sees the `secret-reflector/reflect-to` annotation, parses the target namespace list
3. Creates or updates the Secret in each target namespace
4. Adds a finalizer to clean up reflected copies when the source is deleted
5. Reflects updates (data changes, new keys) automatically

## Quick Start

### Deploy

```bash
kubectl apply -f deploy/manifests.yaml
```

### Use It

```bash
# Annotate any secret to start reflecting
kubectl annotate secret my-secret secret-reflector/reflect-to="ns1,ns2,ns3"

# Verify the mirrors exist
kubectl get secret my-secret -n ns1
```

## Build

```bash
# Local
go build -o manager main.go

# Docker
docker build -t k8s-secret-reflector:latest .
```

## Configuration

| Flag | Default | Description |
|---|---|---|
| `--metrics-bind-address` | `:8080` | Metrics endpoint |
| `--health-probe-bind-address` | `:8081` | Health/readiness probes |
| `--leader-elect` | `false` | Enable leader election (for HA) |

## Annotations

| Annotation | Value | Description |
|---|---|---|
| `secret-reflector/reflect-to` | `ns1,ns2,...` | Comma-separated target namespaces |

## Labels

Reflected copies are labeled with `secret-reflector/reflected: "true"` for easy identification.

## License

MIT — see [LICENSE](LICENSE).

<!-- history: 2026-05-23 -->

<!-- history: 2026-06-01 -->

<!-- history: 2026-06-03 -->

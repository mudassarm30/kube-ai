---
id: kube.kind.ref.create-cluster
type: Reference
title: "kind create cluster"
description: "Creates a local Kubernetes cluster"
tool: kind
version: v0.30.0
generated:
  by: kube
  at: 2026-11-26
sources:
  - "binary: kind create cluster --help (v0.30.0)"
---

# kind create cluster

```text
Creates a local Kubernetes cluster using Docker container 'nodes'

Usage:
  kind create cluster [flags]

Flags:
      --config string       path to a kind config file
  -h, --help                help for cluster
      --image string        node docker image to use for booting the cluster
      --kubeconfig string   sets kubeconfig path instead of $KUBECONFIG or $HOME/.kube/config
  -n, --name string         cluster name, overrides KIND_CLUSTER_NAME, config (default kind)
      --retain              retain nodes for debugging when cluster creation fails
      --wait duration       wait for control plane node to be ready (default 0s)

Global Flags:
  -q, --quiet             silence all stderr output
  -v, --verbosity int32   info log verbosity, higher value produces more output
```

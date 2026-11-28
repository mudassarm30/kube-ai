---
id: kube.kind.skill.multi-node-cluster
type: Skill
title: "Create a local cluster with several nodes (kind)"
description: "kind has no --nodes flag: list the nodes in a config file and pass it with --config."
tool: kind
---

# Create a local cluster with several nodes

kind makes one node unless a config file lists more. There is no `--nodes` flag.

1. Write the config: one `control-plane`, then one `worker` line per extra node (3 nodes = 1 control-plane + 2 workers).

```sh
cat > kind-cluster.yaml <<'EOF'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
- role: control-plane
- role: worker
- role: worker
EOF
```

2. Create the cluster from it (change): `kind create cluster --name dev --config kind-cluster.yaml --wait 180s`
3. Check the nodes (read): `kubectl get nodes -o wide`

kind needs Docker (or Podman) running. Leave out `--image` unless a specific Kubernetes version was asked for.

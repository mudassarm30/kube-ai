---
id: kube.kubectl.skill.cluster-status
type: Skill
title: "Is there a cluster, and is it healthy? (kubectl)"
description: "Which cluster kubectl points at, whether it answers, and the state of its nodes."
tool: kubectl
---

# Is there a cluster, and is it healthy?

- Configured clusters and the current one (read): `kubectl config get-contexts`
- Does the current cluster answer (read): `kubectl cluster-info`
  "connection refused" on localhost:8080 means no cluster is configured at all.
- Nodes and their state (read): `kubectl get nodes -o wide`
- Everything that is not running (read): `kubectl get pods -A --field-selector=status.phase!=Running`
- Switch to another cluster (change): `kubectl config use-context <name>`

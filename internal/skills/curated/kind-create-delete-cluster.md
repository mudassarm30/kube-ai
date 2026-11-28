---
id: kube.kind.skill.create-and-delete-cluster
type: Skill
title: "Create, list and delete local clusters (kind)"
description: "Make a one-node test cluster, see which kind clusters exist, and remove one."
tool: kind
---

# Create, list and delete local clusters

- Create a one-node cluster (change): `kind create cluster --name dev --wait 120s`
- List the clusters kind made (read): `kind get clusters`
- Which cluster kubectl talks to (read): `kubectl config current-context` (kind contexts are named `kind-<name>`)
- Delete a cluster (destructive): `kind delete cluster --name dev`
- Load a local image into the cluster (change): `kind load docker-image my-app:latest --name dev`

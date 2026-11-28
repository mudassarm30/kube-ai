---
id: kube.kubectl.skill.debug-crashing-pod
type: Skill
title: "Find out why a pod is crashing or not starting (kubectl)"
description: "CrashLoopBackOff, Pending, ImagePullBackOff: the four commands that explain it."
tool: kubectl
---

# Find out why a pod is crashing or not starting

1. Find the unhealthy pods (read): `kubectl get pods -A --field-selector=status.phase!=Running`
2. Read its events and state (read): `kubectl describe pod <pod> -n <namespace>`
   - `ImagePullBackOff`: the image name or tag is wrong, or the registry needs credentials.
   - `Pending` with "Insufficient cpu/memory": no node has room; lower the requests or add nodes.
   - `CrashLoopBackOff`: the container starts and exits; read its logs.
3. Logs of the crashing container (read): `kubectl logs <pod> -n <namespace> --previous --tail=100`
4. Recent events in the namespace (read): `kubectl get events -n <namespace> --sort-by=.lastTimestamp`

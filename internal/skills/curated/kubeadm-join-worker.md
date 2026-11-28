---
id: kube.kubeadm.skill.join-worker
type: Skill
title: "Join this Linux machine to a cluster as a worker (kubeadm)"
description: "Get the join command on the control plane, run it on the worker."
tool: kubeadm
---

# Join a worker node

1. On the control plane (read): `kubeadm token create --print-join-command`
2. On the new machine (change), with the values printed above:
   `sudo kubeadm join <control-plane>:6443 --token <token> --discovery-token-ca-cert-hash sha256:<hash>`
3. Back on the control plane (read): `kubectl get nodes`

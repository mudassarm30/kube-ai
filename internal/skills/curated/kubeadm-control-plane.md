---
id: kube.kubeadm.skill.init-control-plane
type: Skill
title: "Make this Linux machine a control-plane node (kubeadm)"
description: "Prerequisites, kubeadm init with a pod network CIDR, kubeconfig for the user, and a CNI."
tool: kubeadm
---

# Make this machine a control-plane node

Needs: Linux, a running container runtime (containerd), swap off, kubelet installed at the same version.

1. Check the machine (read): `sudo kubeadm init phase preflight`
2. Initialize (change): `sudo kubeadm init --pod-network-cidr=10.244.0.0/16`
3. Give your user a kubeconfig (change):
   `mkdir -p $HOME/.kube && sudo cp /etc/kubernetes/admin.conf $HOME/.kube/config && sudo chown $(id -u):$(id -g) $HOME/.kube/config`
4. Install a pod network (change), e.g. Flannel, which matches the CIDR above:
   `kubectl apply -f https://github.com/flannel-io/flannel/releases/latest/download/kube-flannel.yml`
5. Check (read): `kubectl get nodes`
6. The command for workers to join (read): `kubeadm token create --print-join-command`

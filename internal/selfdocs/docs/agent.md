---
id: kube.kube.agent
type: Agent
title: "kube, the Kubernetes shell itself"
description: "kube, the Kubernetes shell itself"
tool: kube
version: self
---

# kube

kube is this shell. Its own settings and features are managed with `kube <command>`; they are not kubectl or
kubeconfig settings. Questions about kube itself (trusted hosts, verbose output, the brain, learned tools) are
answered with these commands.

## Commands

- `kube "<request>"` ask in English; inside the Kube Shell (`kube` with no arguments) just type the request, `!<command>` runs a command and `!` alone switches between prompt mode and shell mode
- `kube install <tool>` install and learn a tool (kubectl, kubeadm, kubelet, kind, minikube, helm)
- `kube tools` what kube has installed and learned
- `kube search <words>` search what kube has learned
- `kube bundle build <tool>` relearn a tool; `kube bundle learn <tool>` have the brain write skills
- `kube trust` / `kube trust add <host>` / `kube trust remove <host>` hosts kube may download tools from
- `kube verbose on|off` show every detail, or just the status line
- `kube model`, `kube model pull`, `kube model use anthropic|openai|auto|none`, `kube model key`, `kube model stop`
- `kube shell --system` your own shell with kube on PATH

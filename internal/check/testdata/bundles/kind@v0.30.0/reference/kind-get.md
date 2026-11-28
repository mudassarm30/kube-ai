---
id: kube.kind.ref.get
type: Reference
title: "kind get"
description: "Gets one of [clusters, nodes, kubeconfig]"
tool: kind
version: v0.30.0
generated:
  by: kube
  at: 2026-11-26
sources:
  - "binary: kind get --help (v0.30.0)"
---

# kind get

```text
Gets one of [clusters, nodes, kubeconfig]

Usage:
  kind get [flags]
  kind get [command]

Available Commands:
  clusters    Lists existing kind clusters by their name
  kubeconfig  Prints cluster kubeconfig
  nodes       Lists existing kind nodes by their name

Flags:
  -h, --help   help for get

Global Flags:
  -q, --quiet             silence all stderr output
  -v, --verbosity int32   info log verbosity, higher value produces more output

Use "kind get [command] --help" for more information about a command.
```

# kube

A terminal that speaks Kubernetes in English. A standalone project.

```
kube                                   # open the kube shell: your normal shell, with kube on PATH
kube "install kubeadm"                 # installs kubeadm + kubelet + kubectl at one version, and learns them
kube "make this node a control plane with pod CIDR 10.244.0.0/16"
kube "deploy nginx with 3 replicas that survives a node failure"
```

One static binary for Linux, macOS and Windows (amd64 and arm64), with no runtime dependencies.

## How it works

**It starts with no knowledge.** A fresh install knows no Kubernetes tool. Each prompt goes through these steps:

1. **Which tools does this need?** The model names the tools (kubectl, helm, kubeadm, kustomize, and so on).
2. **Install what is missing.**
   - A tool with a recipe is downloaded from its official source, and its published checksum must match.
   - A tool with no recipe gets an install source proposed by the model. kube accepts it only over https, only from a
     trusted host, and only with a published checksum that matches. You must also type `yes`.
   - A tool already on PATH is adopted, not reinstalled.
3. **Learn it at the installed version: build its OKF bundle** in `~/.kube-ai/bundles/<tool>@<version>/`:
   - `reference/`: every page of the binary's own `--help` tree, verbatim;
   - `docs/`: the tool's documentation at the git ref matching the version, split into sections;
   - `skills/`: task procedures the model writes from the two folders above, each citing the concepts it used.
     Ids the model invents are dropped.
4. **Plan.** The plan is grounded in the bundles for exactly the installed versions, and it is shown before anything runs.
5. **Check and confirm.** kube rates each step's risk itself; the model can raise a rating but never lower it.
   Changes need `y`; deletes, drains and resets need the word `yes`.
6. **Run, then summarize.** kube stops at the first failed step. Every prompt, plan and command goes to
   `~/.kube-ai/audit.log`.

`tools.lock` pins each tool's binary version and bundle version together. If a binary changes outside kube, kube
reports the drift.

## Models

The binary does not include a model. Add one when you want it:

```
kube model set anthropic                       # your own key: ANTHROPIC_API_KEY, or `kube model key`
kube model set openai --base-url http://localhost:11434/v1 --model qwen2.5-coder:7b   # local: Ollama, llama.cpp, vLLM
kube model set none
```

Without a model, kube still installs named tools (`kube install kubeadm`, `kube "install helm"`), builds their raw
bundles, and answers prompts with keyword (BM25) search over them (`kube search join worker`).

With a remote provider, prompts and command output leave the machine. Tokens, passwords and kubeconfig key material
are redacted first.

## Build

```
go test ./...
./scripts/build.sh          # dist/kube-{linux,darwin,windows}-{amd64,arm64}[.exe] + SHA256SUMS
```

Install from a release folder: `scripts/install.sh` (Linux/macOS) or `scripts/install.ps1` (Windows), with
`KUBE_RELEASE_URL` set.

## Status

This is a prototype. Not done yet:
- a model built into the binary (today a local model runs behind an OpenAI-compatible endpoint);
- the OS keychain for API keys;
- a registry of prebuilt, signed bundles;
- SSH to remote nodes;
- eval-driven skill checks.

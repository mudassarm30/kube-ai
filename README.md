# Kube Shell

A terminal that speaks Kubernetes in English. A standalone project.

## Install

| OS | Installer | What it sets up |
|---|---|---|
| Windows 10/11 | `KubeShell-Setup-<v>-windows-amd64.exe` (or `-arm64`) | Start Menu and optional desktop shortcut, `kube` on PATH, "Open Kube Shell here" on folders, a Windows Terminal profile, an uninstaller in Settings → Apps. No admin rights needed. |
| macOS 11+ | `KubeShell-<v>-macos-universal.pkg` or `.zip` | `Kube Shell.app` in Applications (Intel + Apple Silicon); the `.pkg` also links `kube` into `/usr/local/bin`. |
| Debian/Ubuntu | `kube-shell_<v>_amd64.deb` | `/usr/bin/kube` and a "Kube Shell" entry in the application menu. |
| Fedora/RHEL/SUSE | `kube-shell-<v>.x86_64.rpm` | Same as the .deb. |
| Any Linux | `kube-shell-<v>-linux-amd64.tar.gz` | Run `./install.sh`: installs to `~/.local/bin` with a menu entry. |

Open **Kube Shell** from the menu. It is kube's own shell, built into the binary, so it behaves the same on every OS:
- POSIX `sh` syntax, with variables, pipes, loops, history (↑) and Tab completion;
- programs on your PATH run as usual;
- on Windows, `ls`, `cat`, `grep`, `cp`, `rm` and other common commands are built in.

Ask in English with `kube "<what you want>"`.

```
kube                                   # open the Kube Shell (built in; `kube shell --system` uses your own shell)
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

Build every installer: `VERSION=0.1.0 ./packaging/build-installers.sh` writes them to `dist/installers/`.
It needs `makensis` and `zip`, plus `nfpm` and `lipo` installed with `go install`. The macOS `.pkg` (signed and
notarized when the Apple IDs are set) is built on a Mac by `packaging/macos/build-pkg.sh`. Pushing a `v*` tag runs
`.github/workflows/release.yml`, which builds everything and publishes a release.

## Status

This is a prototype. Not done yet:
- a model built into the binary (today a local model runs behind an OpenAI-compatible endpoint);
- the OS keychain for API keys;
- a registry of prebuilt, signed bundles;
- SSH to remote nodes;
- eval-driven skill checks.

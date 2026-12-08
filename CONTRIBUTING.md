# Contributing to kube

Thanks for helping. kube turns plain English into Kubernetes work: it answers questions, plans commands and runs
them only after you agree, and writes YAML that the cluster's API server accepts. Every part of it can get better.

## Build and test

You need Go (see `go.mod` for the version).

```bash
git clone https://github.com/mudassarm30/kube-ai && cd kube-ai
go build -o kube ./cmd/kube
go test ./...
```

Try it against any cluster your kubeconfig points at (minikube, kind, k3d, or a real one):

```bash
./kube "what is a configmap?"
./kube --dry-run "create a deployment named web with nginx:1.27 and 3 replicas"
```

The first prompt offers to download a local model (no account needed). To use a hosted model instead:
`./kube model use anthropic --model haiku` (or `openai`, `gemini`, `groq`, `ollama`, ...), then `./kube model key`.

## Where things live

| Path | What it does |
|---|---|
| `cmd/kube` | the CLI entry point and subcommands |
| `internal/agent` | routing a prompt, planning, checking and repairing plans, running steps, answers, YAML files (`manifest.go`) |
| `internal/llm` | model providers: built-in llama.cpp, Anthropic, any OpenAI-compatible API |
| `internal/localmodel` | downloads and runs the built-in brain |
| `internal/check` | checks commands against each tool's own `--help` |
| `internal/okfindex`, `internal/bundle` | the knowledge bundles kube builds from each tool's help and docs |
| `internal/kshell` | the built-in Kube Shell |
| `packaging/` | installers for Linux, macOS and Windows (`packaging/build-installers.sh`) |
| `demo/` | the scripts that record the demo video from a real session |

## Good places to start

- **Prompts that go wrong.** Run kube on your own tasks; when a plan is wrong, open an issue with the prompt, the
  output of `kube -v "<prompt>"` and which brain you used. A failing prompt plus a test is the best kind of PR.
- **Deterministic fixes.** kube repairs common mistakes without the model (see `objects.go` and `repair.go`):
  more of these make small local models reliable.
- **YAML.** More checks in `CheckManifests`, Helm and Kustomize support.
- **Providers.** Try kube with your provider and fix what its API rejects (`internal/llm/openai.go`).
- **Packaging.** Homebrew, winget, Scoop, AUR, Snap.
- **Docs and translations.**

## Rules

- **Never commit secrets.** kube stores API keys in `~/.kube-ai/credentials-*` (mode 0600), outside the repo.
  Don't paste keys into issues, tests or fixtures; use obvious fakes like `sk-test-123`.
- **Safety first.** kube shows a plan and asks before anything changes the cluster, and destructive steps need a
  typed `yes`. Keep it that way: a change must never lower the risk kube detects for a command (`risk.go`).
- **Tests.** Add or update tests with each change and run `go test ./...` and `gofmt -l .` before you push.
- Keep PRs small and focused, with a short description of what changed and why.
- By contributing, you agree that your contributions are licensed under the [MIT License](LICENSE).

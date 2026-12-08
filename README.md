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

Open **Kube Shell** from the menu, or run `kube`. kube is AI first, so the shell starts in **prompt mode**: just
type what you want, with no `kube "..."` around it. Put `!` in front of a line to run it as a command, as in Claude Code:

```
⎈ kube · minikube  ~ ❯ show me every pod that is not running
⎈ kube · minikube  ~ ❯ write a deployment yaml for redis with a service on port 6379
⎈ kube · minikube  ~ ❯ !kubectl get pods -A | grep -v Running
⎈ kube · minikube  ~ ❯ !
  shell mode: lines run as commands. Type ! to go back to asking kube.
⎈ kube · minikube  ~ $ ls *.yaml
```

- `!<command>` runs one command; `!` alone switches to **shell mode** (prompt `$`) and back.
- `cd`, `exit` and `kube ...` lines (`kube install helm`, `kube model`) run as commands in either mode; `help` explains the modes.
- Commands run in kube's own shell, built into the binary, so they behave the same on every OS: POSIX `sh` syntax
  with variables, pipes and loops; programs on your PATH run as usual; on Windows `ls`, `cat`, `grep`, `cp`, `rm` and
  other common commands are built in. History (↑) and Tab completion work in both modes.

Outside the Kube Shell, ask with `kube "<what you want>"`.

```
kube                                   # open the Kube Shell (built in; `kube shell --system` uses your own shell)
kube "install kubeadm"                 # installs kubeadm + kubelet + kubectl at one version, and learns them
kube "make this node a control plane with pod CIDR 10.244.0.0/16"
kube "deploy nginx with 3 replicas that survives a node failure"
```

One static binary for Linux, macOS and Windows (amd64 and arm64), with no runtime dependencies.

## How it works

**It starts with no tools and no bundles.** A fresh install knows no Kubernetes tool. Each prompt goes through these steps:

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
   It is also grounded in the cluster: kube looks up the pods, workloads and namespaces the prompt names
   (`demopod` is a bare Pod in `default` with an `nginx` container), so "restart nginx in demopod" becomes
   `kubectl exec demopod -- nginx -s reload`, not a rollout of a Deployment that doesn't exist. A plan that names
   a namespace, pod or workload the cluster doesn't have is sent back to be fixed before it is shown.
5. **Check and confirm.** kube rates each step's risk itself; the model can raise a rating but never lower it.
   Changes need `y`; deletes, drains and resets need the word `yes`.
6. **Run, then summarize.** kube stops at the first failed step. Every prompt, plan and command goes to
   `~/.kube-ai/audit.log`.

`tools.lock` pins each tool's binary version and bundle version together. If a binary changes outside kube, kube
reports the drift.

## What you see

By default kube stays quiet, the way Claude Code does. While it works it shows one live status line, an animated
glyph with what it is doing and for how long:

```
✻ Installing kubectl v1.37.3… reading the docs 2/5  11s
✶ Thinking…  6s
```

When each piece of work finishes, that line turns into a single result (`✓ kubectl v1.37.3 ready · learned 157
concepts`).

- **Questions about concepts** ("what is a ConfigMap?", "difference between a Deployment and a StatefulSet",
  "how do I roll back a release?") get a written answer, with example commands or YAML where they help. Nothing runs.
  kube tells these apart from questions about your cluster by their wording ("my", "do I have", "which", "show", a name
  the cluster has); when a hosted brain is in use, it decides the unclear ones.
- **Questions about your cluster** ("is there a cluster?", "which version of kubectl do I have?") run their read-only commands behind
  the status line and end with the answer:
  `● The version of kubectl you have is v1.37.3.`
  When you asked to see something ("show me all pods", "list my contexts"), the output itself is shown above the
  answer.
- **YAML files** ("write a deployment yaml for nginx with 3 replicas and a service on port 80", "generate a
  configmap yaml named app-config with LOG_LEVEL=debug", "add a readiness probe to web.yaml") are written as files.
  kube writes them with current API versions, matching labels and selectors, resource requests and limits, probes
  and pinned image tags, then checks them: the YAML parses, every object is complete, each selector matches its
  pods, each Service reaches a pod template, and every kind you asked for is there. With a cluster, the API server
  checks them too (`kubectl apply --dry-run=server`, nothing is changed). What fails goes back to the brain to fix
  (up to two rounds). New files are shown with line numbers, a file you named is shown as a diff, and nothing is
  written until you say yes (overwriting needs an explicit `y`). Files go only under the current directory. When
  the cluster accepted them, kube then offers to apply them, as a normal plan.
- **Changes** are shown as a plan first and need your yes. They then run behind the status line
  (`✻ Running 1/2… kubectl create deployment …`) and end the same way, with what happened.
- **Interactive commands** (`exec -it`, `logs -f`, `--watch`, `edit`, `port-forward`) run attached to your terminal.

A guard checks the brain's answer against the output: if it names a version, address or port that the output
does not contain, kube shows the real output instead.

`-v` shows everything for one command: download URLs and checksums, the docs fetched, file paths, which concepts
the brain was given, and how long each stage took. `kube verbose on` keeps it that way; `kube verbose off` (the
default) goes back to quiet.

## The brain

kube thinks with a small language model that runs on your own computer, offline. The installers stay small:
the first time Kube Shell opens, it offers to download the brain once (about 1.1 GB, resumable and
checksum-verified). It contains:

- the runtime: llama.cpp's `llama-server`, pinned to release `b12835`, for each OS and CPU;
- **small** (the default): Qwen2.5-Coder 1.5B Instruct, Q4_K_M, 1.0 GB;
- **medium**: Qwen2.5-Coder 3B Instruct, 2.0 GB, which writes better plans;
- **large**: Qwen2.5-Coder 7B Instruct, 4.7 GB, stronger on open-ended tasks. It needs about 8 GB of free memory
  and is 4-6x slower than small on a CPU (30-75 s per plan on 4 cores). kube uses the best tier you have
  downloaded; `kube model use local --model small` picks one;
- **embed**: bge-small-en v1.5, 37 MB, for semantic search over bundles.

```
kube model                 # which brain answers
kube model pull [medium|large]   # download (or upgrade) the brain
kube model use anthropic   # use a hosted model instead (your key: kube model key)
kube model use anthropic --model haiku   # Claude Haiku 5.5: fast and cheap (also: sonnet, opus)
kube model use groq --model llama-3.3-70b-versatile   # any OpenAI-compatible provider (see below)
kube model use openai --base-url https://my-llm.example/v1 --model my-model
kube model use auto        # back to the built-in brain
kube model stop            # stop the brain's background server
```

**Any provider.** Besides Anthropic, kube speaks the OpenAI-compatible chat API, with presets for `openai`, `gemini`,
`groq`, `openrouter`, `deepseek`, `mistral`, `xai`, `together`, `ollama` and `lmstudio`; any other compatible
endpoint works with `--base-url`. Providers differ in what they accept, so kube starts with the strictest request
(a JSON schema the reply must match) and, when a provider rejects a feature, steps down: JSON mode with the schema in
the prompt, then the schema in the prompt alone; it also drops `temperature` for models that reject it, uses
`max_completion_tokens` where `max_tokens` is refused, and stays under a provider's output cap. What works is
remembered for the rest of the run.

Keys are stored per provider (`kube model key` stores the key for the provider in use, in a file only you can
read), so a key is only ever sent to the provider it was saved for. Environment variables also work:
`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GROQ_API_KEY`, and so on.

kube starts the brain on `127.0.0.1` when a prompt needs it and leaves it running, so the next prompt is fast.

**Why a small model is enough.** It never has to remember Kubernetes:
- **Routing:** keyword rules pick the tools for most prompts without a model call.
- **Retrieval:** the OKF index hands the model only the few concepts that matter.
- **Schemas:** every reply is held to a JSON schema (grammar-constrained decoding locally, structured outputs on
  Anthropic), so it can only return a valid plan.

A hosted model gets a larger budget: more concepts, every tool's overview, a summary after each run, and skills
written while a tool installs.

## Problems kube can't fix by itself

Some failures have nothing to do with the plan, and kube never "repairs" those by rewriting commands:
- **Before running a plan,** kube checks that every program it uses is installed, and that prerequisites are in
  place: kind and minikube need Docker or Podman installed and running.
- **When a command fails,** kube sorts the failure into one of these:
  - a program is missing;
  - Docker isn't running;
  - permission was refused;
  - no cluster answers;
  - the command itself is wrong.

  Only the last one is repaired. The others get a plain explanation and what to do. Docker Desktop, for example,
  is an application kube can't install, so kube says where to get it.

## kube knows itself

Questions about kube itself ("how do I add a trusted url?", "turn on verbose output") are answered from a small
built-in OKF bundle about kube's own commands, not guessed from kubectl. "How do I…" and "what is…" questions get
an answer, with the commands to use, rather than a plan that runs.

`kube trust` lists the hosts kube may download tools from, and `kube trust add <host>` adds one, for example a
company mirror. Downloads still need https and a published checksum, and every install still asks first.

## Checked against the docs, and learning from mistakes

The brain can still write a command that doesn't exist, so kube checks every plan before it runs.

- **Checking:** each command's subcommands and flags are compared with that tool's own `--help` pages in its
  bundle, at the installed version. `kind create cluster --nodes=3` is caught right there: kind has no `--nodes`.
- **Repairing:** kube sends the problem back to the brain together with the real help page and the matching docs
  (for kind, the config-file section on `nodes:`), and asks for a corrected plan, up to twice. A change that
  fails when it runs gets one repair too.
- **Lessons:** each correction is saved as a Lesson concept in `bundles/_lessons`. It records what was asked,
  what was wrong, and what works instead. Lessons are indexed and rank above everything else, so the next similar
  request starts from the fix (`✻ Learned: kind create cluster has no flag --nodes`). They survive relearning
  or upgrading a tool.

A plan the checker still can't verify is shown with a warning and always asks before it runs.

**Curated skills.** A small brain plans far better from a procedure than from raw documentation. So kube ships
short, exact skills for the requests people make most:
- a multi-node kind cluster;
- creating and deleting local clusters;
- deploying and exposing an app;
- whether a cluster exists and is healthy;
- debugging a crashing pod;
- updates and rollbacks;
- kubeadm init and join;
- Helm basics.

When a tool is learned, its skills are added to its bundle, but only if every command in them passes the checker
against that version's `--help`.

## The OKF index

Each bundle gets an `okf.index` when it's built:
- concept metadata;
- a BM25 inverted index;
- one int8-quantized vector per concept, from the embed model.

Search mixes keyword and semantic scores and expands plain English into Kubernetes terms ("expose" → service,
ingress; "keeps crashing" → logs, describe, CrashLoopBackOff), so it finds the right page even without a model.
A search takes milliseconds: `kube search my pod keeps crashing`.

On the built-in brain, task skills are written on request (`kube bundle learn <tool>`) because that takes minutes
on a laptop CPU. With a hosted model they're written while the tool installs.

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

## License

kube is open source under the [MIT License](LICENSE). Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

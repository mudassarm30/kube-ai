---
id: kube.kube.skill.brain
type: Skill
title: "Choose and manage kube's brain (kube model)"
description: "Choose and manage kube's brain (kube model)"
tool: kube
version: self
---

# kube's brain

kube plans with a small model that runs on this computer. It is downloaded once after installation.

- Which brain answers: `kube model`
- Download it (or the better, larger one): `kube model pull` / `kube model pull medium`
- Use a hosted model instead: `kube model use anthropic`, then `kube model key` to store the API key
- Any OpenAI-compatible server (Ollama, vLLM): `kube model use openai --base-url http://localhost:11434/v1 --model <name>`
- Back to the built-in brain: `kube model use auto`; turn models off: `kube model use none`
- Stop the brain's background server: `kube model stop`

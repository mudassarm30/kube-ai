---
id: kube.kube.skill.learning
type: Skill
title: "How kube learns tools, and its lessons (kube install, kube bundle)"
description: "How kube learns tools, and its lessons (kube install, kube bundle)"
tool: kube
version: self
---

# Learning tools

kube starts with no tools. When a request needs one, it installs it from the official source and learns it: an
OKF bundle with every --help page and the docs for exactly that version, plus curated skills.

- Install and learn now: `kube install helm`
- What is learned: `kube tools`
- Relearn after an upgrade: `kube bundle build kubectl`
- Search what kube knows: `kube search rolling update`

kube checks every plan against the tools' own --help before running it. When it corrects a plan, it saves a
lesson so it does not repeat the mistake.

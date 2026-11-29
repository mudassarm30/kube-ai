---
id: kube.kube.skill.data
type: Skill
title: "Where kube keeps its data, and how to reset it"
description: "Where kube keeps its data, and how to reset it"
tool: kube
version: self
---

# kube's data

Everything lives in the .kube-ai folder in your home folder (%USERPROFILE%\.kube-ai on Windows):
bin (installed tools), bundles (what kube learned, including _lessons), models (the brain), tools.lock,
config.json, audit.log (every prompt, plan and command) and history.

To start over, delete that folder. Your Kubernetes clusters and kubeconfig are not touched.
On Windows, if kube.exe is blocked after downloading: right-click it, Properties, tick Unblock.

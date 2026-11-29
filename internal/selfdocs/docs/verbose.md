---
id: kube.kube.skill.verbose
type: Skill
title: "Show more or less detail while kube works (kube verbose)"
description: "Show more or less detail while kube works (kube verbose)"
tool: kube
version: self
---

# Verbose output

By default kube shows one status line while it works and a short result. To see everything (download URLs,
checksums, docs fetched, which knowledge the brain used, timings, raw command output):

- For one command: add `-v`, e.g. `kube -v "show me all pods"`
- Always: `kube verbose on`; back to quiet: `kube verbose off`

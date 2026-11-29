---
id: kube.kube.skill.trusted-hosts
type: Skill
title: "Add or remove a trusted download host (kube trust)"
description: "Add or remove a trusted download host (kube trust)"
tool: kube
version: self
---

# Trusted download hosts

kube downloads tools only over https, only from trusted hosts, and only with a published checksum. The built-in
trusted hosts are github.com, dl.k8s.io, get.helm.sh, storage.googleapis.com and releases.hashicorp.com.

- See the list: `kube trust`
- Trust another host (for example a company mirror): `kube trust add downloads.example.com`
- Remove it again: `kube trust remove downloads.example.com`

Only exact host names, no wildcards. Every install from a host still asks for confirmation.
Applications such as Docker Desktop are not tools kube installs; get them from their website.

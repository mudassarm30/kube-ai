---
id: kube.kube.skill.docker-for-kind
type: Skill
title: "Docker is needed for local clusters (kind)"
description: "Docker is needed for local clusters (kind)"
tool: kube
version: self
---

# Docker for local clusters

kind runs Kubernetes nodes as containers, so it needs Docker (or Podman) installed and running. kube cannot
install Docker Desktop: it is an application.

- Windows and macOS: install Docker Desktop from https://www.docker.com/products/docker-desktop/, start it, and
  wait until it says it is running.
- Linux: install Docker Engine (https://docs.docker.com/engine/install/) and start it: `sudo systemctl start docker`
- Check that it runs: `docker info`

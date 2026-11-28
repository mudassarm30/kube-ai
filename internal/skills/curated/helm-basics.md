---
id: kube.helm.skill.install-upgrade-uninstall
type: Skill
title: "Install, upgrade and remove a chart (helm)"
description: "Add a repository, install a chart as a release, list, upgrade and uninstall it."
tool: helm
---

# Install, upgrade and remove a chart

1. Add the repository (change): `helm repo add bitnami https://charts.bitnami.com/bitnami && helm repo update`
2. Install a release (change): `helm install my-redis bitnami/redis --namespace data --create-namespace`
3. List releases (read): `helm list -A`
4. Change settings (change): `helm upgrade my-redis bitnami/redis --namespace data --set replica.replicaCount=2`
5. Remove it (destructive): `helm uninstall my-redis --namespace data`

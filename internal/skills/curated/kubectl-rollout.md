---
id: kube.kubectl.skill.update-restart-rollback
type: Skill
title: "Update an image, restart or roll back a Deployment (kubectl)"
description: "Rolling updates: change the image, restart pods, watch progress, undo."
tool: kubectl
---

# Update, restart or roll back a Deployment

- New image (change): `kubectl set image deployment/web nginx=nginx:1.27`
- Restart all pods without changing anything (change): `kubectl rollout restart deployment/web`
- Watch it finish (read): `kubectl rollout status deployment/web --timeout=180s`
- History (read): `kubectl rollout history deployment/web`
- Go back to the previous version (change): `kubectl rollout undo deployment/web`

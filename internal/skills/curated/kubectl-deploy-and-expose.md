---
id: kube.kubectl.skill.deploy-and-expose
type: Skill
title: "Deploy an app and expose it (kubectl)"
description: "Run an image as a Deployment with N replicas and put a Service in front of it."
tool: kubectl
---

# Deploy an app and expose it

1. Create the Deployment (change): `kubectl create deployment web --image=nginx --replicas=3`
2. Expose it inside the cluster (change): `kubectl expose deployment web --port=80 --target-port=80`
   For access from outside on a node port add `--type=NodePort`; on a cloud load balancer `--type=LoadBalancer`.
3. Wait until it is ready (read): `kubectl rollout status deployment/web --timeout=120s`
4. Check (read): `kubectl get deployment,service,pods -l app=web`
5. Reach it from this machine (interactive): `kubectl port-forward service/web 8080:80`

Change the replica count later with `kubectl scale deployment web --replicas=5`.

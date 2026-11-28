package okfindex

// Kubernetes vocabulary: plain-English words people type, mapped to the terms the
// documentation and --help pages actually use. This is what lets "expose my app"
// find Services and "it keeps crashing" find logs, describe and CrashLoopBackOff,
// without a model and without embeddings.
var vocab = map[string][]string{
	"expose":       {"service", "expose", "ingress", "port", "nodeport", "loadbalancer"},
	"publish":      {"service", "ingress", "expose"},
	"internet":     {"ingress", "loadbalancer", "service"},
	"url":          {"ingress", "service"},
	"scale":        {"scale", "replicas", "autoscale", "hpa"},
	"autoscale":    {"autoscale", "hpa", "horizontalpodautoscaler", "metrics"},
	"replicas":     {"replicas", "scale", "deployment"},
	"crash":        {"crashloopbackoff", "logs", "describe", "events", "debug"},
	"crashing":     {"crashloopbackoff", "logs", "describe", "events", "debug"},
	"failing":      {"logs", "describe", "events", "debug"},
	"broken":       {"debug", "describe", "events", "logs"},
	"debug":        {"debug", "describe", "logs", "events", "exec"},
	"why":          {"describe", "events", "logs"},
	"restart":      {"rollout", "restart"},
	"rollback":     {"rollout", "undo", "history"},
	"undo":         {"rollout", "undo"},
	"update":       {"set", "image", "rollout", "apply", "patch"},
	"upgrade":      {"upgrade", "plan", "apply"},
	"deploy":       {"deployment", "apply", "create"},
	"app":          {"deployment", "pod", "service"},
	"application":  {"deployment", "pod", "service"},
	"run":          {"run", "deployment", "pod"},
	"container":    {"pod", "container", "image"},
	"image":        {"image", "set"},
	"config":       {"configmap", "config"},
	"settings":     {"configmap", "config"},
	"password":     {"secret"},
	"credentials":  {"secret"},
	"secret":       {"secret"},
	"storage":      {"persistentvolumeclaim", "pvc", "storageclass", "volume"},
	"disk":         {"persistentvolumeclaim", "pvc", "volume"},
	"volume":       {"volume", "persistentvolumeclaim", "pvc"},
	"permission":   {"rbac", "role", "rolebinding", "auth", "can-i", "serviceaccount"},
	"permissions":  {"rbac", "role", "rolebinding", "auth", "can-i", "serviceaccount"},
	"access":       {"rbac", "role", "rolebinding", "auth", "can-i"},
	"user":         {"rbac", "serviceaccount", "kubeconfig", "config"},
	"namespace":    {"namespace", "ns"},
	"project":      {"namespace"},
	"node":         {"node", "nodes", "drain", "cordon"},
	"nodes":        {"node", "nodes", "role", "worker", "control-plane", "multi-node", "config"},
	"multi":        {"multi-node", "nodes", "role", "worker"},
	"worker":       {"join", "node", "token", "worker"},
	"join":         {"join", "token", "discovery"},
	"control":      {"control-plane", "init"},
	"master":       {"control-plane", "init"},
	"bootstrap":    {"init", "join", "kubeadm"},
	"cluster":      {"cluster", "init", "create", "cluster-info"},
	"certificate":  {"certs", "certificate", "renew", "expiration"},
	"certificates": {"certs", "certificate", "renew", "expiration"},
	"cert":         {"certs", "certificate", "renew"},
	"expire":       {"expiration", "certs", "renew"},
	"token":        {"token", "join"},
	"network":      {"cni", "networkpolicy", "network", "pod-network-cidr"},
	"firewall":     {"networkpolicy"},
	"dns":          {"coredns", "dns", "service"},
	"logs":         {"logs"},
	"log":          {"logs"},
	"shell":        {"exec", "attach"},
	"ssh":          {"exec", "debug"},
	"copy":         {"cp"},
	"port":         {"port-forward", "port", "service"},
	"forward":      {"port-forward"},
	"cpu":          {"top", "resources", "limits", "requests", "metrics"},
	"memory":       {"top", "resources", "limits", "requests", "metrics"},
	"usage":        {"top", "metrics"},
	"health":       {"probe", "liveness", "readiness", "describe"},
	"cron":         {"cronjob"},
	"schedule":     {"cronjob", "taint", "toleration", "affinity"},
	"job":          {"job", "cronjob"},
	"backup":       {"etcd", "snapshot", "backup"},
	"chart":        {"chart", "helm", "install", "repo"},
	"package":      {"chart", "helm"},
	"context":      {"config", "use-context", "current-context", "get-contexts"},
	"switch":       {"use-context", "config"},
	"delete":       {"delete"},
	"remove":       {"delete", "uninstall", "reset"},
	"reset":        {"reset"},
	"drain":        {"drain", "cordon"},
	"maintenance":  {"drain", "cordon", "uncordon"},
	"ha":           {"high-availability", "control-plane", "stacked", "etcd"},
	"available":    {"high-availability", "replicas", "poddisruptionbudget", "disruptions"},
	"resilient":    {"replicas", "poddisruptionbudget", "disruptions", "affinity"},
	"tolerant":     {"replicas", "poddisruptionbudget", "disruptions", "affinity"},
	"secure":       {"rbac", "networkpolicy", "securitycontext", "pod-security"},
	"overlay":      {"kustomize", "overlay", "kustomization"},
}

type term struct {
	term   string
	weight float64
}

// Expand returns the query terms plus their Kubernetes synonyms at a lower weight.
func Expand(toks []string) []term {
	seen := map[string]bool{}
	var out []term
	for _, t := range toks {
		if !seen[t] {
			seen[t] = true
			out = append(out, term{t, 1})
		}
	}
	for _, t := range toks {
		for _, s := range vocab[t] {
			if !seen[s] {
				seen[s] = true
				out = append(out, term{s, 0.6})
			}
		}
	}
	return out
}

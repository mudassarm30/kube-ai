package agent

// Cluster objects: the pods, workloads and namespaces a prompt names, looked up on
// the cluster before planning. A small model cannot tell "demopod" the pod from
// "demopod" a namespace or a Deployment; kube can, by asking the cluster, and gives
// the brain the facts instead of letting it guess. Plans are then checked against
// the same inventory: a namespace, pod or workload that does not exist is caught
// before anything runs.

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/check"
)

// Object is one pod, workload or namespace on the cluster.
type Object struct {
	Kind       string // Pod, Deployment, StatefulSet, DaemonSet, Namespace
	Name       string
	Namespace  string
	Phase      string   // pods
	Containers []string // "name (image)"
	Owner      string   // pods: "Deployment web", "StatefulSet db", ... ("" = a bare pod)
	Replicas   int      // workloads
}

// Inventory is what the cluster has, read once per prompt.
type Inventory struct {
	Objects []Object
}

const clusterTool = "cluster" // Issue.Tool for findings about the cluster, not a tool's --help

// loadInventory reads pods, workloads and namespaces in one kubectl call.
func loadInventory() *Inventory {
	p := kubectlPath()
	if p == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p, "get", "pods,deployments,statefulsets,daemonsets,namespaces",
		"-A", "-o", "json", "--request-timeout=5s").Output()
	if err != nil {
		return nil
	}
	inv, err := parseInventory(out)
	if err != nil {
		return nil
	}
	return inv
}

type k8sList struct {
	Items []struct {
		Kind     string `json:"kind"`
		Metadata struct {
			Name            string `json:"name"`
			Namespace       string `json:"namespace"`
			OwnerReferences []struct {
				Kind string `json:"kind"`
				Name string `json:"name"`
			} `json:"ownerReferences"`
		} `json:"metadata"`
		Spec struct {
			Replicas   *int `json:"replicas"`
			Containers []struct {
				Name  string `json:"name"`
				Image string `json:"image"`
			} `json:"containers"`
		} `json:"spec"`
		Status struct {
			Phase string `json:"phase"`
		} `json:"status"`
	} `json:"items"`
}

var rsHashRe = regexp.MustCompile(`-[a-z0-9]{6,10}$`)

func parseInventory(raw []byte) (*Inventory, error) {
	var l k8sList
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	inv := &Inventory{}
	for _, it := range l.Items {
		o := Object{Kind: it.Kind, Name: it.Metadata.Name, Namespace: it.Metadata.Namespace}
		switch it.Kind {
		case "Pod":
			o.Phase = it.Status.Phase
			for _, c := range it.Spec.Containers {
				o.Containers = append(o.Containers, fmt.Sprintf("%s (image %s)", c.Name, c.Image))
			}
			if refs := it.Metadata.OwnerReferences; len(refs) > 0 {
				o.Owner = refs[0].Kind + " " + refs[0].Name
				if refs[0].Kind == "ReplicaSet" {
					o.Owner = "Deployment " + rsHashRe.ReplaceAllString(refs[0].Name, "")
				}
			}
		case "Deployment", "StatefulSet", "DaemonSet":
			if it.Spec.Replicas != nil {
				o.Replicas = *it.Spec.Replicas
			}
		case "Namespace":
		default:
			continue
		}
		inv.Objects = append(inv.Objects, o)
	}
	return inv, nil
}

func (inv *Inventory) namespaces() []string {
	var out []string
	for _, o := range inv.Objects {
		if o.Kind == "Namespace" {
			out = append(out, o.Name)
		}
	}
	sort.Strings(out)
	return out
}

// find returns the objects of a kind (any kind when kind is "") with this name, in
// namespace ns (any namespace when ns is "").
func (inv *Inventory) find(kind, name, ns string) []Object {
	var out []Object
	for _, o := range inv.Objects {
		if strings.EqualFold(o.Name, name) && (kind == "" || o.Kind == kind) &&
			(ns == "" || o.Kind == "Namespace" || o.Namespace == ns) {
			out = append(out, o)
		}
	}
	return out
}

var promptWordRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]*[A-Za-z0-9]`)

const maxFacts = 8

// Facts describes the cluster objects the prompt names (and pods whose containers it
// names), in sentences a small model can follow.
func (inv *Inventory) Facts(prompt string) []string {
	if inv == nil {
		return nil
	}
	var facts []string
	seen := map[string]bool{}
	add := func(o Object, via string) {
		key := o.Kind + "/" + o.Namespace + "/" + o.Name
		if seen[key] || len(facts) >= maxFacts {
			return
		}
		seen[key] = true
		facts = append(facts, describe(o, via))
	}
	for _, w := range promptWordRe.FindAllString(prompt, -1) {
		w = strings.ToLower(strings.TrimRight(w, "."))
		for _, o := range inv.Objects {
			if strings.EqualFold(o.Name, w) {
				add(o, "")
			}
		}
		for _, o := range inv.Objects { // "restart nginx": a container named nginx
			if o.Kind != "Pod" || o.Namespace == "kube-system" {
				continue
			}
			for _, c := range o.Containers {
				if strings.EqualFold(strings.SplitN(c, " ", 2)[0], w) {
					add(o, w)
				}
			}
		}
	}
	if len(facts) > 0 {
		ns := inv.namespaces()
		if len(ns) > 15 {
			ns = append(ns[:15], "…")
		}
		facts = append(facts, "The namespaces on the cluster are: "+strings.Join(ns, ", ")+". Any other name is not a namespace.")
	}
	return facts
}

func describe(o Object, container string) string {
	switch o.Kind {
	case "Namespace":
		return fmt.Sprintf("%q is a namespace.", o.Name)
	case "Pod":
		var b strings.Builder
		if container != "" {
			fmt.Fprintf(&b, "%q is a container in pod %q. ", container, o.Name)
		}
		fmt.Fprintf(&b, "%q is a Pod in namespace %s (%s), with containers: %s.", o.Name, o.Namespace,
			strings.ToLower(o.Phase), strings.Join(o.Containers, ", "))
		c := ""
		if len(o.Containers) > 1 {
			c = " -c " + strings.SplitN(o.Containers[0], " ", 2)[0]
			if container != "" {
				c = " -c " + container
			}
		}
		if o.Owner == "" {
			fmt.Fprintf(&b, " No Deployment or other controller manages it (a bare pod): `kubectl rollout restart` cannot restart it, and a deleted bare pod does not come back.")
		} else {
			fmt.Fprintf(&b, " It is managed by %s.", o.Owner)
		}
		fmt.Fprintf(&b, " To run a command inside it, such as reloading or restarting a program in its container: kubectl exec %s -n %s%s -- <command>.",
			o.Name, o.Namespace, c)
		return b.String()
	default:
		return fmt.Sprintf("%q is a %s in namespace %s with %d replicas. To restart its pods: kubectl rollout restart %s/%s -n %s.",
			o.Name, o.Kind, o.Namespace, o.Replicas, strings.ToLower(o.Kind), o.Name, o.Namespace)
	}
}

var kindAliases = map[string]string{
	"deployment": "Deployment", "deployments": "Deployment", "deploy": "Deployment",
	"statefulset": "StatefulSet", "statefulsets": "StatefulSet", "sts": "StatefulSet",
	"daemonset": "DaemonSet", "daemonsets": "DaemonSet", "ds": "DaemonSet",
	"pod": "Pod", "pods": "Pod", "po": "Pod",
	"namespace": "Namespace", "namespaces": "Namespace", "ns": "Namespace",
}

// Check finds kubectl commands in a plan that name a namespace, pod or workload the
// cluster does not have. Names an earlier step creates (or mentions) are not checked.
func (inv *Inventory) Check(p *Plan) []Issue {
	if inv == nil {
		return nil
	}
	var issues []Issue
	var earlier strings.Builder
	for i, st := range p.Steps {
		for _, seg := range segmentSplit.Split(strings.Split(st.Command, "\n")[0], -1) {
			args := check.ShellFields(seg)
			for len(args) > 0 && (args[0] == "sudo" || strings.Contains(args[0], "=")) {
				args = args[1:]
			}
			if len(args) < 2 || !strings.HasSuffix(strings.TrimSuffix(args[0], ".exe"), "kubectl") {
				noteCreates(&earlier, seg)
				continue
			}
			for _, ref := range kubectlRefs(args[1:]) {
				if regexp.MustCompile(`(^|[^A-Za-z0-9-])` + regexp.QuoteMeta(ref.name) + `($|[^A-Za-z0-9-])`).MatchString(earlier.String()) {
					continue
				}
				if problem := inv.missing(ref); problem != "" {
					issues = append(issues, Issue{Step: i + 1, Tool: clusterTool, Command: strings.TrimSpace(seg),
						Problem: problem, Valid: strings.Join(inv.Facts(ref.name), " ")})
				}
			}
			noteCreates(&earlier, seg)
		}
		if strings.Contains(st.Command, "\n") {
			noteCreates(&earlier, st.Command) // a here-document manifest
		}
	}
	return issues
}

var createsRe = regexp.MustCompile(`(?i)\b(create|apply|run|expose|replace|install|upgrade)\b|<<`)

// noteCreates remembers a command that can create objects, so names it introduces are not flagged later.
func noteCreates(b *strings.Builder, cmd string) {
	if createsRe.MatchString(cmd) {
		b.WriteString(cmd + "\n")
	}
}

var segmentSplit = regexp.MustCompile(`\|\||&&|[|;]`)

type objRef struct {
	kind, name, ns string
}

// kubectlRefs lists the namespace and the objects a kubectl command line names.
func kubectlRefs(args []string) []objRef {
	ns, allNS := "", false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			i = len(args) // what follows runs inside the container
		case a == "-n" || a == "--namespace":
			if i+1 < len(args) {
				ns = args[i+1]
				i++
			}
		case strings.HasPrefix(a, "--namespace="):
			ns = strings.TrimPrefix(a, "--namespace=")
		case strings.HasPrefix(a, "-n") && len(a) > 2 && !strings.HasPrefix(a, "--"):
			ns = a[2:]
		case a == "-A" || a == "--all-namespaces":
			allNS = true
		case a == "-c" || a == "--container" || a == "-f" || a == "--filename" || a == "-l" || a == "--selector" ||
			a == "-o" || a == "--output" || a == "--context" || a == "--kubeconfig" || a == "--image" || a == "--tail":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			pos = append(pos, a)
		}
	}
	var refs []objRef
	if ns != "" && !allNS {
		refs = append(refs, objRef{kind: "Namespace", name: ns})
	}
	if len(pos) == 0 {
		return refs
	}
	named := func(kind, name string) {
		if k, ok := kindAliases[strings.ToLower(kind)]; ok && name != "" {
			refs = append(refs, objRef{kind: k, name: name, ns: ns})
		}
	}
	typed := func(words []string) { // "deployment/web" or "deployment web"
		if len(words) == 0 {
			return
		}
		if k, n, ok := strings.Cut(words[0], "/"); ok {
			named(k, n)
		} else if len(words) > 1 {
			named(words[0], words[1])
		}
	}
	switch pos[0] {
	case "rollout":
		if len(pos) > 2 {
			typed(pos[2:])
		}
	case "scale":
		typed(pos[1:])
	case "exec", "logs", "attach", "port-forward":
		if len(pos) > 1 {
			if strings.Contains(pos[1], "/") {
				typed(pos[1:2])
			} else {
				named("pod", pos[1])
			}
		}
	case "cp":
		for _, p := range pos[1:] {
			if pod, _, ok := strings.Cut(p, ":"); ok && pod != "" && !strings.Contains(pod, `\`) && len(pod) > 1 {
				podNS := ns
				if n, name, ok := strings.Cut(pod, "/"); ok {
					podNS, pod = n, name
					refs = append(refs, objRef{kind: "Namespace", name: n})
				}
				refs = append(refs, objRef{kind: "Pod", name: pod, ns: podNS})
			}
		}
	}
	return refs
}

// missing says what is wrong with a reference, or "" if the cluster has it.
func (inv *Inventory) missing(r objRef) string {
	if len(inv.find(r.kind, r.name, r.ns)) > 0 {
		return ""
	}
	where := ""
	if r.ns != "" {
		where = " in namespace " + r.ns
	}
	what := fmt.Sprintf("names %s %q%s, which does not exist on the cluster", strings.ToLower(r.kind), r.name, where)
	if others := inv.find("", r.name, ""); len(others) > 0 {
		o := others[0]
		if o.Kind == "Namespace" {
			what += fmt.Sprintf("; %q is a namespace", o.Name)
		} else {
			what += fmt.Sprintf("; %q is a %s in namespace %s", o.Name, o.Kind, o.Namespace)
		}
	}
	return what
}

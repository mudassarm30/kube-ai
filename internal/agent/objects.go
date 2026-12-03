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
	rollout        bool // the target of kubectl rollout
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
			n := len(refs)
			if _, isKind := kindAliases[strings.ToLower(pos[2])]; strings.Contains(pos[2], "/") || (isKind && len(pos) > 3) {
				typed(pos[2:])
			} else {
				refs = append(refs, objRef{name: pos[2], ns: ns}) // a name with no kind: kubectl rejects it
			}
			for i := n; i < len(refs); i++ {
				refs[i].rollout = true
			}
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
	if r.rollout {
		found := inv.find(r.kind, r.name, r.ns)
		if r.kind == "" || r.kind == "Pod" {
			for _, o := range found {
				switch o.Kind {
				case "Pod":
					return fmt.Sprintf("cannot work: kubectl rollout restarts Deployments, StatefulSets and DaemonSets, never a pod; %q is a Pod", o.Name)
				case "Deployment", "StatefulSet", "DaemonSet":
					return fmt.Sprintf("cannot work: kubectl rollout needs the kind before the name: %s/%s", strings.ToLower(o.Kind), o.Name)
				}
			}
		}
		if len(found) > 0 {
			return ""
		}
		if r.kind == "" {
			r.kind = "workload"
		}
	}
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

// serverReloads: how to restart the server program in a container without restarting
// the pod, by the container's name or image. A reload keeps changes made inside the
// container (a copied config file); recreating the pod would lose them.
var serverReloads = []struct {
	match       *regexp.Regexp
	name        string
	check, load string
}{
	{regexp.MustCompile(`(?i)nginx|openresty`), "nginx", "nginx -t", "nginx -s reload"},
	{regexp.MustCompile(`(?i)httpd|apache`), "Apache httpd", "apachectl -t", "apachectl -k graceful"},
	{regexp.MustCompile(`(?i)haproxy`), "HAProxy", "haproxy -c -f /usr/local/etc/haproxy/haproxy.cfg", "kill -HUP 1"},
}

var (
	restartPodRe = regexp.MustCompile(`(?i)\b(restart|recreate|bounce|reload)\b.*\b(the\s+)?pod\b(\s+\S+)?\s*$|\b(restart|recreate|bounce)\s+(the\s+)?pod\b`)
	programRe    = regexp.MustCompile(`(?i)\b(nginx|openresty|apache|httpd|haproxy|server|service|process|program|daemon|config|configuration|reload)\b`)
	restartRe    = regexp.MustCompile(`(?i)\b(restart|reload|bounce|recreate|reboot)\b`)
	notRestartRe = regexp.MustCompile(`(?i)^\s*(how|why|what|when|where|which|does|did|do|is|are|was|were|should|show|list|get|describe|explain)\b|\b(logs?|history|status|count|times)\b|\?\s*$`)
)

// named lists the pods and workloads the prompt names: by their own name, or else (for
// pods) by the name of one of their containers.
func (inv *Inventory) named(prompt string) []Object {
	var exact, byContainer []Object
	seen := map[string]bool{}
	for _, w := range promptWordRe.FindAllString(prompt, -1) {
		for _, o := range inv.Objects {
			key := o.Kind + "/" + o.Namespace + "/" + o.Name
			if o.Kind == "Namespace" || seen[key] {
				continue
			}
			if strings.EqualFold(o.Name, w) {
				exact = append(exact, o)
				seen[key] = true
				continue
			}
			if o.Kind != "Pod" || o.Namespace == "kube-system" {
				continue
			}
			for _, c := range o.Containers {
				if strings.EqualFold(strings.SplitN(c, " ", 2)[0], w) {
					byContainer = append(byContainer, o)
					seen[key] = true
					break
				}
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return byContainer
}

// RestartPlan plans "restart X" from the cluster's facts alone, when X is exactly one
// pod or workload: a small brain gets this wrong in a new way each time, and the right
// plan follows from what X is. It returns nil when the prompt is not that request.
func (inv *Inventory) RestartPlan(prompt string) *Plan {
	if inv == nil || !restartRe.MatchString(prompt) || notRestartRe.MatchString(prompt) {
		return nil
	}
	objs := inv.named(prompt)
	if len(objs) != 1 {
		return nil
	}
	steps, note := inv.restartObject(objs[0], prompt)
	return &Plan{Explanation: note, Steps: steps}
}

// restartObject: how to restart a workload, a pod managed by one, or a bare pod.
func (inv *Inventory) restartObject(o Object, prompt string) ([]Step, string) {
	switch o.Kind {
	case "Deployment", "StatefulSet", "DaemonSet":
		return []Step{{Command: fmt.Sprintf("kubectl rollout restart %s/%s -n %s", strings.ToLower(o.Kind), o.Name, o.Namespace),
			Why: "replaces its pods one by one", Risk: RiskChange}}, fmt.Sprintf("Restarts the pods of %s %s.", o.Kind, o.Name)
	}
	if kind, name, ok := strings.Cut(o.Owner, " "); ok && (kind == "Deployment" || kind == "StatefulSet" || kind == "DaemonSet") {
		return []Step{{Command: fmt.Sprintf("kubectl rollout restart %s/%s -n %s", strings.ToLower(kind), name, o.Namespace),
				Why: fmt.Sprintf("%s is managed by %s; restarting it replaces the pod", o.Name, o.Owner), Risk: RiskChange}},
			fmt.Sprintf("%s is managed by %s, so this restarts %s's pods.", o.Name, o.Owner, name)
	}
	return inv.restartBarePod(o, prompt)
}

// Fix corrects, without the brain, the plans a small model gets wrong most: a
// `kubectl rollout` aimed at a pod, at a workload named without its kind, or at
// nothing (a selector). The step is replaced by the restart that fits what the
// object really is (see restartObject). It returns nil when nothing applies.
func (inv *Inventory) Fix(p *Plan, prompt string) *Plan {
	if inv == nil {
		return nil
	}
	changed := false
	out := &Plan{Explanation: p.Explanation, Question: p.Question}
	var notes []string
	for _, st := range p.Steps {
		args := check.ShellFields(st.Command)
		if strings.Contains(st.Command, "\n") || segmentSplit.MatchString(st.Command) || len(args) < 3 ||
			!strings.HasSuffix(strings.TrimSuffix(args[0], ".exe"), "kubectl") || args[1] != "rollout" || args[2] != "restart" {
			out.Steps = append(out.Steps, st)
			continue
		}
		var target *objRef
		for _, r := range kubectlRefs(args[1:]) {
			if r.rollout {
				r := r
				target = &r
			}
		}
		var obj *Object
		switch {
		case target == nil: // `rollout restart --selector=...` or no resource at all
			if objs := inv.named(prompt); len(objs) == 1 {
				obj = &objs[0]
			}
		case inv.missing(*target) != "":
			for _, o := range inv.find("", target.name, target.ns) {
				if o.Kind != "Namespace" {
					o := o
					obj = &o
					break
				}
			}
		}
		if obj == nil {
			out.Steps = append(out.Steps, st)
			continue
		}
		steps, note := inv.restartObject(*obj, prompt)
		out.Steps = append(out.Steps, steps...)
		notes = append(notes, note)
		changed = true
	}
	if !changed {
		return nil
	}
	out.Explanation = strings.Join(notes, " ")
	return out
}

func (inv *Inventory) restartBarePod(pod Object, prompt string) ([]Step, string) {
	// the program in it (nginx, ...) is reloaded in place unless the pod itself was asked for
	if programRe.MatchString(prompt) || !restartPodRe.MatchString(prompt) {
		for _, c := range pod.Containers {
			cname := strings.SplitN(c, " ", 2)[0]
			for _, r := range serverReloads {
				if !r.match.MatchString(c) {
					continue
				}
				dashC := ""
				if len(pod.Containers) > 1 {
					dashC = " -c " + cname
				}
				exec := fmt.Sprintf("kubectl exec %s -n %s%s -- ", pod.Name, pod.Namespace, dashC)
				return []Step{
						{Command: exec + r.check, Why: "checks the " + r.name + " configuration first", Risk: RiskRead},
						{Command: exec + r.load, Why: "reloads " + r.name + " with its current configuration", Risk: RiskChange},
					}, fmt.Sprintf("%s is a bare pod (no Deployment), so kubectl cannot restart it; this checks %s's configuration and reloads %s inside the %s container, keeping any files you changed in it.",
						pod.Name, r.name, r.name, cname)
			}
		}
	}
	return []Step{{
		Command: fmt.Sprintf("kubectl get pod %s -n %s -o yaml | kubectl replace --force -f -", pod.Name, pod.Namespace),
		Why:     "deletes the pod and creates it again from its own spec", Risk: RiskDestructive,
	}}, fmt.Sprintf("%s is a bare pod (no Deployment), so it is restarted by deleting it and creating it again from its own spec. Files changed inside its containers are lost.", pod.Name)
}

package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/install"
	"github.com/mudassarm30/kube-ai/internal/learn"
	"github.com/mudassarm30/kube-ai/internal/llm"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// ErrExplained: the problem was already explained to the user; nothing more to print.
var ErrExplained = errors.New("explained")

// Need is one tool a prompt requires.
type Need struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

var toolNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

// identifyTools asks the model which command-line tools the task needs.
func identifyTools(model llm.Provider, prompt string) ([]Need, error) {
	lf, _ := lock.Load()
	var known []string
	for _, n := range install.Names() {
		known = append(known, fmt.Sprintf("%s (%s)", n, install.Recipes[n].Description))
	}
	var have []string
	for _, t := range lf.Sorted() {
		have = append(have, t.Name+" "+t.Version)
	}
	sort.Strings(have)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	reply, err := model.Complete(ctx, llm.Request{
		System: "You decide which command-line tools a Kubernetes task needs. Reply with JSON only.",
		Schema: toolsSchema, MaxTokens: 300, Fast: true,
		User: fmt.Sprintf(`Machine: %s/%s.
Tools kube has recipes for: %s.
Tools already installed: %s.
Task: %s

Which command-line tools must be available to do this task? Name each by its binary name (e.g. kubectl, helm,
kubeadm, kind, kustomize, istioctl, cilium, argocd, velero). Only tools actually needed; at most 4. A tool needed
only on another machine does not count.

Reply with ONLY JSON: {"tools":[{"name":"...","why":"..."}]}`, runtime.GOOS, runtime.GOARCH, strings.Join(known, "; "), orNone(have), prompt)})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []Need `json:"tools"`
	}
	if err := learn.Decode(reply, &out); err != nil {
		return nil, err
	}
	var needs []Need
	for _, n := range out.Tools {
		n.Name = strings.ToLower(strings.TrimSpace(n.Name))
		if toolNameRe.MatchString(n.Name) && n.Name != "kube" {
			needs = append(needs, n)
		}
	}
	if len(needs) > 4 {
		needs = needs[:4]
	}
	return needs, nil
}

// ensureTool makes sure a tool is installed and learned:
// installed with a bundle → nothing; installed without one → learn it;
// on PATH but unknown to kube → adopt and learn; a recipe exists → install;
// otherwise ask the model for an install source (vetted by install.InstallProposal).
func ensureTool(model llm.Provider, n Need, opt Options) error {
	if n.Name == "kube" {
		return nil // kube's knowledge of itself is built in
	}
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	if _, ok := lf.Tools[n.Name]; ok {
		return install.EnsureBundle(n.Name, opt.WithDocs)
	}
	if _, err := exec.LookPath(n.Name); err == nil {
		install.Adopt()
		if lf, _ = lock.Load(); lf.Tools[n.Name].Name != "" {
			return install.EnsureBundle(n.Name, opt.WithDocs)
		}
	}
	if r, ok := install.Recipes[n.Name]; ok {
		if !r.Supported(runtime.GOOS) {
			return fmt.Errorf("%s runs only on %s", n.Name, strings.Join(r.OSes, "/"))
		}
		return install.InstallFor(n.Name, "This needs "+n.Name+", which kube hasn't learned yet", opt.WithDocs)
	}
	if a, ok := appFor(n.Name); ok {
		ui.Info("%s %s is an application kube can't install for you. %s", ui.Amber("●"), a.Name, a.how())
		return ErrExplained
	}
	if model == nil {
		return fmt.Errorf("no recipe for %s and no model to find one", n.Name)
	}
	p, err := proposeSource(model, n)
	if err != nil {
		return err
	}
	err = install.InstallProposal(p, opt.WithDocs)
	var untrusted *install.UntrustedError
	if errors.As(err, &untrusted) {
		ui.Info("%s kube only downloads from hosts you trust, and %s isn't one of them.", ui.Amber("●"), ui.Bold(untrusted.Host))
		ui.Info("  If you trust it: %s, then ask again.", ui.Brand("kube trust add "+untrusted.Host))
		return ErrExplained
	}
	return err
}

func proposeSource(model llm.Provider, n Need) (install.Proposal, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	reply, err := model.Complete(ctx, llm.Request{
		System:    "You give official download locations for command-line tools. Reply with JSON only. Never invent a URL you are not confident is the project's own release asset.",
		MaxTokens: 500,
		User: fmt.Sprintf(`Give the official release download of %s (a single static binary, or an archive containing it) for %s/%s,
from the project's own releases, plus the URL of the checksum file published with it. Allowed hosts: %s.

Reply with ONLY JSON:
{"name":"%s","description":"one line","version":"vX.Y.Z","url":"https://...","checksumUrl":"https://...",
 "archive":"" or "tar.gz" or "zip","member":"path/inside/archive or empty","fileName":"asset file name as it appears in the checksum file"}`,
			n.Name, runtime.GOOS, runtime.GOARCH, strings.Join(install.TrustedHosts, ", "), n.Name)})
	if err != nil {
		return install.Proposal{}, err
	}
	var p install.Proposal
	if err := learn.Decode(reply, &p); err != nil {
		return p, err
	}
	p.Name = n.Name
	return p, nil
}

var toolsSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{"tools": map[string]any{"type": "array", "items": map[string]any{
		"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "why": map[string]any{"type": "string"}},
		"required": []string{"name", "why"}, "additionalProperties": false}}},
	"required": []string{"tools"}, "additionalProperties": false,
}

// routes map words in a prompt to the tool that does the work. They decide most
// prompts instantly, so the model is asked only when nothing matches.
var routes = []struct {
	tool string
	re   *regexp.Regexp
}{
	{"kube", regexp.MustCompile(`(?i)\b(kube (itself|shell|tool)|this (shell|tool)|trusted?( (url|urls|host|hosts|list))?|verbose|the brain|brain|kube model|lessons?|bundles?|okf|kube install|kube search)\b`)},
	{"helm", regexp.MustCompile(`(?i)\b(helm|charts?|chart repo|bitnami|helm release)\b`)},
	{"kind", regexp.MustCompile(`(?i)\b(kind|local (test )?cluster|cluster (in|on) docker|test cluster|throwaway cluster)\b`)},
	{"kubeadm", regexp.MustCompile(`(?i)\b(kubeadm|control[ -]plane( node)?|join (a |this )?(worker|node)|worker node|bootstrap|this (machine|node|server) (as|into)|certs? (renew|expir)|upgrade the cluster)\b`)},
	{"kustomize", regexp.MustCompile(`(?i)\b(kustomize|kustomization|overlays?)\b`)},
	{"kubectl", regexp.MustCompile(`(?i)\b(kubectl|pods?|deploy(ment)?s?|services?|svc|namespaces?|nodes?|logs?|scale|replicas?|secrets?|configmaps?|ingress(es)?|apply|yaml|manifests?|rollout|restart|crash\w*|events?|cronjobs?|jobs?|daemonsets?|statefulsets?|pvcs?|volumes?|rbac|roles?|service ?accounts?|contexts?|clusters?|expose|port-forward|exec|top|hpa|autoscal\w*|containers?|images?|workloads?|apps?|labels?|taints?)\b`)},
}

// Route picks the tools a prompt needs from keywords; empty when nothing matches.
func Route(prompt string) []Need {
	var out []Need
	specific := false
	for _, r := range routes {
		if r.tool == "kubectl" && specific {
			// another tool already covers the task; kubectl joins only if Kubernetes objects are named too
			if !regexp.MustCompile(`(?i)\b(pods?|deployments?|services?|namespaces?|nodes?|logs?|secrets?|ingress)\b`).MatchString(prompt) {
				continue
			}
		}
		if r.re.MatchString(prompt) {
			out = append(out, Need{Name: r.tool, Why: "named or implied by the request"})
			if r.tool != "kubectl" {
				specific = true
			}
		}
	}
	for _, n := range namedTools(prompt) {
		if !hasNeed(out, n) {
			out = append(out, Need{Name: n, Why: "named in the request"})
		}
	}
	if len(out) == 1 && out[0].Name == "kube" {
		return out // a question about kube itself needs no Kubernetes tool
	}
	if (specific || len(out) > 0) && runtime.GOOS != "linux" {
		// kubeadm only runs on Linux nodes; on Windows/macOS a cluster request routes to kind instead
		for i, n := range out {
			if n.Name == "kubeadm" {
				out[i] = Need{Name: "kind", Why: "kubeadm runs only on Linux; kind gives a cluster here"}
			}
		}
	}
	return out
}

func hasNeed(ns []Need, name string) bool {
	for _, n := range ns {
		if n.Name == name {
			return true
		}
	}
	return false
}

// namedTools finds tool names written in the prompt itself (used when there is no model).
func namedTools(prompt string) []string {
	var out []string
	words := map[string]bool{}
	for _, w := range regexp.MustCompile(`[a-z0-9-]+`).FindAllString(strings.ToLower(prompt), -1) {
		words[w] = true
	}
	for _, n := range install.Names() {
		if words[n] {
			out = append(out, n)
		}
	}
	return out
}

func orNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}

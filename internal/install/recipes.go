// Package install holds deterministic install recipes. The model decides WHAT to
// install; a recipe decides HOW: official source, checksum, OS and architecture.
package install

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/fetch"
)

// Artifact is one downloadable file for one OS/arch.
type Artifact struct {
	URL      string
	SHAURL   string
	Archive  string // "", "tar.gz" or "zip"
	Member   string // path of the binary inside the archive
	FileName string // name used to match a multi-line checksum file
}

type Recipe struct {
	Name        string
	Description string
	OSes        []string // empty = every OS
	// Requires lists tools installed alongside, at the same version when SameVersion is set.
	Requires    []string
	SameVersion bool
	// VersionArgs prints the version of an already installed binary.
	VersionArgs []string
	Latest      func() (string, error)
	Artifact    func(version, goos, goarch string) Artifact
	// Docs are the curated documentation pages for this tool's bundle.
	Docs DocSet
	// NodeNotes are host-level prerequisites the recipe does not change by itself.
	NodeNotes []string
	// Needs are programs that must be installed (and running) for the tool to work.
	Needs []Prereq
}

// Prereq is something a tool depends on that kube does not install itself.
type Prereq struct {
	Name    string     // shown to the user, e.g. "Docker"
	AnyOf   []string   // programs that satisfy it, e.g. docker, podman
	Running [][]string // per AnyOf entry: a command that succeeds only when it is running
}

// DocSet names docs in a git repository; Ref picks the git ref for a version.
type DocSet struct {
	RawBase string // e.g. https://raw.githubusercontent.com/kubernetes/website
	Refs    func(version string) []string
	Pages   []string
}

func k8sLatest() (string, error) {
	v, _, err := fetch.Text("https://dl.k8s.io/release/stable.txt")
	return strings.TrimSpace(v), err
}

func k8sBinary(name string) func(string, string, string) Artifact {
	return func(v, goos, goarch string) Artifact {
		file := name
		if goos == "windows" {
			file += ".exe"
		}
		u := fmt.Sprintf("https://dl.k8s.io/release/%s/bin/%s/%s/%s", v, goos, goarch, file)
		return Artifact{URL: u, SHAURL: u + ".sha256", FileName: file}
	}
}

// k8sWebsiteRefs: older releases live on release-<minor> branches of kubernetes/website;
// the current release is documented on main.
func k8sWebsiteRefs(v string) []string {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) >= 2 {
		return []string{"release-" + parts[0] + "." + parts[1], "main"}
	}
	return []string{"main"}
}

var k8sDocs = func(pages ...string) DocSet {
	return DocSet{RawBase: "https://raw.githubusercontent.com/kubernetes/website", Refs: k8sWebsiteRefs, Pages: pages}
}

var Recipes = map[string]*Recipe{
	"kubectl": {
		Name: "kubectl", Description: "Kubernetes command-line client",
		VersionArgs: []string{"version", "--client", "-o", "yaml"},
		Latest:      k8sLatest, Artifact: k8sBinary("kubectl"),
		Docs: k8sDocs(
			"content/en/docs/reference/kubectl/quick-reference.md",
			"content/en/docs/tasks/run-application/run-stateless-application-deployment.md",
			"content/en/docs/tasks/run-application/horizontal-pod-autoscale-walkthrough.md",
			"content/en/docs/tasks/debug/debug-application/debug-running-pod.md",
			"content/en/docs/concepts/workloads/pods/disruptions.md",
		),
	},
	"kubeadm": {
		Name: "kubeadm", Description: "Bootstraps Kubernetes control-plane and worker nodes",
		OSes:        []string{"linux"},
		Requires:    []string{"kubelet", "kubectl"},
		SameVersion: true,
		VersionArgs: []string{"version", "-o", "short"},
		Latest:      k8sLatest, Artifact: k8sBinary("kubeadm"),
		Docs: k8sDocs(
			"content/en/docs/setup/production-environment/tools/kubeadm/install-kubeadm.md",
			"content/en/docs/setup/production-environment/tools/kubeadm/create-cluster-kubeadm.md",
			"content/en/docs/setup/production-environment/tools/kubeadm/high-availability.md",
			"content/en/docs/setup/production-environment/tools/kubeadm/troubleshooting-kubeadm.md",
			"content/en/docs/tasks/administer-cluster/kubeadm/kubeadm-upgrade.md",
			"content/en/docs/tasks/administer-cluster/kubeadm/kubeadm-certs.md",
		),
		NodeNotes: []string{
			"a container runtime (containerd or CRI-O) running, with the systemd cgroup driver",
			"swap disabled (or kubelet configured to tolerate it)",
			"kernel modules overlay and br_netfilter loaded; net.ipv4.ip_forward=1",
			"a kubelet systemd unit (kube can write one: ask `kube \"set up the kubelet service\"`)",
			"ports 6443, 2379-2380, 10250 open between nodes",
		},
	},
	"kubelet": {
		Name: "kubelet", Description: "The node agent that runs pods",
		OSes:        []string{"linux"},
		VersionArgs: []string{"--version"},
		Latest:      k8sLatest, Artifact: k8sBinary("kubelet"),
	},
	"kind": {
		Name: "kind", Description: "Runs local Kubernetes clusters in containers (needs Docker or Podman)",
		Needs: []Prereq{{Name: "Docker", AnyOf: []string{"docker", "podman"},
			Running: [][]string{{"docker", "info"}, {"podman", "info"}}}},
		VersionArgs: []string{"version"},
		Latest:      func() (string, error) { return "v0.30.0", nil }, // pinned; override with kind@<version>
		Artifact: func(v, goos, goarch string) Artifact {
			file := fmt.Sprintf("kind-%s-%s", goos, goarch)
			u := fmt.Sprintf("https://github.com/kubernetes-sigs/kind/releases/download/%s/%s", v, file)
			return Artifact{URL: u, SHAURL: u + ".sha256sum", FileName: file}
		},
		Docs: DocSet{
			RawBase: "https://raw.githubusercontent.com/kubernetes-sigs/kind",
			Refs:    func(v string) []string { return []string{v, "main"} },
			Pages:   []string{"site/content/docs/user/quick-start.md", "site/content/docs/user/configuration.md"},
		},
	},
	"minikube": {
		Name: "minikube", Description: "Runs a local Kubernetes cluster (needs Docker, Podman or a VM driver)",
		Needs: []Prereq{{Name: "Docker", AnyOf: []string{"docker", "podman"},
			Running: [][]string{{"docker", "info"}, {"podman", "info"}}}},
		VersionArgs: []string{"version", "--short"},
		Latest:      func() (string, error) { return "v1.37.0", nil }, // pinned; override with minikube@<version>
		Artifact: func(v, goos, goarch string) Artifact {
			file := fmt.Sprintf("minikube-%s-%s", goos, goarch)
			if goos == "windows" {
				file += ".exe"
			}
			u := fmt.Sprintf("https://github.com/kubernetes/minikube/releases/download/%s/%s", v, file)
			return Artifact{URL: u, SHAURL: u + ".sha256", FileName: file}
		},
		Docs: DocSet{
			RawBase: "https://raw.githubusercontent.com/kubernetes/minikube",
			Refs:    func(v string) []string { return []string{v, "master"} },
			Pages:   []string{"site/content/en/docs/start/_index.md", "site/content/en/docs/commands/start.md", "site/content/en/docs/handbook/controls.md"},
		},
	},
	"helm": {
		Name: "helm", Description: "Kubernetes package manager",
		VersionArgs: []string{"version", "--short"},
		Latest:      func() (string, error) { return "v3.19.0", nil }, // pinned; override with helm@<version>
		Artifact: func(v, goos, goarch string) Artifact {
			ext, archive := "tar.gz", "tar.gz"
			if goos == "windows" {
				ext, archive = "zip", "zip"
			}
			file := fmt.Sprintf("helm-%s-%s-%s.%s", v, goos, goarch, ext)
			u := "https://get.helm.sh/" + file
			return Artifact{URL: u, SHAURL: u + ".sha256sum", Archive: archive,
				Member: fmt.Sprintf("%s-%s/helm", goos, goarch) + map[bool]string{true: ".exe"}[goos == "windows"], FileName: file}
		},
	},
}

func (r *Recipe) Supported(goos string) bool {
	if len(r.OSes) == 0 {
		return true
	}
	for _, o := range r.OSes {
		if o == goos {
			return true
		}
	}
	return false
}

// Names lists the known recipes.
func Names() []string {
	return []string{"kubectl", "kubeadm", "kubelet", "kind", "minikube", "helm"}
}

var _ = runtime.GOOS

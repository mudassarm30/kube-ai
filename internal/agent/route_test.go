package agent

import (
	"runtime"
	"testing"
)

func TestRoute(t *testing.T) {
	cases := map[string][]string{
		"show me all pods in every namespace":        {"kubectl"},
		"install the bitnami redis chart":            {"helm"},
		"create a local test cluster":                {"kind"},
		"build my kustomize overlay for staging":     {"kustomize"},
		"deploy nginx with 3 replicas and expose it": {"kubectl"},
		"write me a haiku":                           nil,
		"install the redis chart and show its pods":  {"helm", "kubectl"},
	}
	if runtime.GOOS == "linux" {
		cases["make this machine a control plane node"] = []string{"kubeadm", "kubectl"}
	}
	for prompt, want := range cases {
		got := Route(prompt)
		if len(got) != len(want) {
			t.Errorf("Route(%q) = %v, want %v", prompt, got, want)
			continue
		}
		for i := range want {
			if got[i].Name != want[i] {
				t.Errorf("Route(%q) = %v, want %v", prompt, got, want)
			}
		}
	}
}

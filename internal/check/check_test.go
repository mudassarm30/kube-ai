package check

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/lock"
)

func TestValidateAgainstBundledHelp(t *testing.T) {
	abs, _ := filepath.Abs("testdata")
	t.Setenv("KUBE_AI_HOME", abs)
	lf := &lock.File{Tools: map[string]lock.Tool{
		"kind":    {Name: "kind", Version: "v0.30.0", Bundle: "kind@v0.30.0"},
		"kubectl": {Name: "kubectl", Version: "v1.37.3", Bundle: "kubectl@v1.37.3"},
	}}
	cases := map[string]string{ // command -> expected problem ("" = valid)
		"kind create cluster --nodes=3":                                       "has no flag --nodes",
		"kind create cluster --name demo --config kind.yaml --wait 120s":      "",
		"kind create clusters":                                                `has no subcommand "clusters"`,
		"kind get clusters":                                                   "",
		"kubectl get pods -A":                                                 "",
		"kubectl get pods --all-namespaces -n default -o wide":                "",
		"kubectl get pods --namespace kube-system --context kind-demo":        "",
		"kubectl create deployment web --image=nginx --replicas=3":            "",
		"kubectl create deployment web --image=nginx --replica=3":             "has no flag --replica",
		"kubectl scale deployment web --replicas=5":                           "",
		"kubectl exec -it web -- sh -c 'ls --color'":                          "",
		"kubectl get pods -A | grep -v Running":                               "",
		"cat > kind.yaml <<'EOF'\nkind: Cluster\nnodes:\n- role: worker\nEOF": "",
		"kubectl apply -f - <<'EOF'":                                          "",
	}
	for cmd, want := range cases {
		issues := Commands([]string{cmd}, lf)
		got := ""
		if len(issues) > 0 {
			got = issues[0].Problem
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
		if want != "" && len(issues) > 0 && !strings.Contains(issues[0].String(), "accepts") {
			t.Errorf("%q: issue should list what is valid: %s", cmd, issues[0])
		}
	}
}

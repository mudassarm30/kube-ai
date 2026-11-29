package agent

import (
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/lock"
)

func TestPreflightExplainsMissingDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // a computer without docker or podman
	t.Setenv("KUBE_AI_HOME", t.TempDir())
	lf := &lock.File{Tools: map[string]lock.Tool{"kind": {Name: "kind", Path: "/opt/kind", Bundle: "kind@v0.30.0"}}}
	p := &Plan{Steps: []Step{
		{Command: "cat > kind.yaml <<'EOF'\nkind: Cluster\nEOF"},
		{Command: "kind create cluster --config kind.yaml"},
	}}
	probs := Preflight(p, lf)
	if len(probs) != 1 || !strings.Contains(probs[0].Message, "needs Docker") {
		t.Fatalf("got %v", probs)
	}

	p = &Plan{Steps: []Step{{Command: "docker run --rm -d nginx"}}}
	probs = Preflight(p, lf)
	if len(probs) != 1 || !strings.Contains(probs[0].Message, "can't install it for you") {
		t.Fatalf("a missing app should be explained, got %v", probs)
	}
}

func TestClassifyFailure(t *testing.T) {
	for out, want := range map[string]string{
		`ERROR: failed to create cluster: failed to get docker info: exec: "docker": executable file not found in %PATH%`: FailMissing,
		"Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?":             FailNotRunning,
		"The connection to the server localhost:8080 was refused - did you specify the right host or port?":              FailUnreachable,
		"Error: unknown flag: --nodes":                                                                                  FailPlan,
		`Error from server (Forbidden): pods is forbidden: User "dev" cannot list resource "pods"`:                      FailPermission,
	} {
		if got := ClassifyFailure(out); got != want {
			t.Errorf("ClassifyFailure(%q) = %s, want %s", out, got, want)
		}
	}
}

func TestDockerRunRmIsNotDestructive(t *testing.T) {
	if got := Classify("docker run --rm -d --name web nginx", "change"); got != RiskChange {
		t.Errorf("docker run --rm classified %s", got)
	}
	if got := Classify("rm -rf ./build", "change"); got != RiskDestructive {
		t.Errorf("rm -rf classified %s", got)
	}
}

func TestQuestionsAboutKubeRouteToKube(t *testing.T) {
	for _, q := range []string{"how to add a url in the trusted urls", "turn on verbose output", "which brain are you using"} {
		got := Route(q)
		if len(got) != 1 || got[0].Name != "kube" {
			t.Errorf("Route(%q) = %v", q, got)
		}
	}
	if !howRe.MatchString("how to add a url in the trusted urls") || howRe.MatchString("create a cluster") {
		t.Error("how-to detection is off")
	}
}

package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/llm"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/okfindex"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// scripted is a fake brain that returns its replies in order and records what it was asked.
type scripted struct {
	replies []Plan
	asked   []string
}

func (s *scripted) Complete(_ context.Context, r llm.Request) (string, error) {
	s.asked = append(s.asked, r.User)
	p := s.replies[0]
	s.replies = s.replies[1:]
	b, _ := json.Marshal(p)
	return string(b), nil
}
func (s *scripted) Name() string       { return "scripted" }
func (s *scripted) Remote() bool       { return false }
func (s *scripted) Budget() llm.Budget { return llm.SmallBudget }

func TestCheckerRepairsAPlanAndRecordsALesson(t *testing.T) {
	home := t.TempDir()
	if out, err := exec.Command("cp", "-r", "../check/testdata/bundles", home).CombinedOutput(); err != nil {
		t.Fatalf("copy fixtures: %v %s", err, out)
	}
	t.Setenv("KUBE_AI_HOME", home)
	lf := &lock.File{Tools: map[string]lock.Tool{"kind": {Name: "kind", Version: "v0.30.0", Bundle: "kind@v0.30.0"}}}

	bad := &Plan{Explanation: "x", Steps: []Step{{Command: "kind create cluster --nodes=3", Risk: "change"}}}
	good := Plan{Explanation: "x", Steps: []Step{
		{Command: "cat > kind.yaml <<'EOF'\nkind: Cluster\nnodes:\n- role: control-plane\n- role: worker\n- role: worker\nEOF", Risk: "change"},
		{Command: "kind create cluster --config kind.yaml", Risk: "change"},
	}}
	brain := &scripted{replies: []Plan{good}}
	think := ui.Start("Thinking")
	fixed, unresolved := checkAndRepair(context.Background(), brain, bad, "create a cluster with 3 nodes", "system", lf, nil, nil, think)
	think.Done("")

	if len(unresolved) != 0 || planCommands(fixed) != planCommands(&good) {
		t.Fatalf("repair not accepted: unresolved=%v plan=%s", unresolved, planCommands(fixed))
	}
	if !strings.Contains(brain.asked[0], "has no flag --nodes") || !strings.Contains(brain.asked[0], "--config") {
		t.Errorf("the brain was not told what was wrong and what is valid:\n%s", brain.asked[0])
	}
	lessonsDir := filepath.Join(home, "bundles", "_lessons")
	files, _ := os.ReadDir(lessonsDir)
	if len(files) < 2 { // the lesson and its okf.index
		t.Fatalf("no lesson recorded in %s", lessonsDir)
	}
	ix, ok := okfindex.Load("_lessons")
	if !ok {
		t.Fatal("lessons not indexed")
	}
	hits := okfindex.Search([]*okfindex.Index{ix}, "kind cluster with 3 nodes", okfindex.Options{K: 1})
	if len(hits) == 0 || hits[0].Doc.Type != "Lesson" || !strings.Contains(hits[0].Body(), "--config kind.yaml") {
		t.Fatalf("the next similar request does not find the lesson: %v", hits)
	}
}

func TestLearnedInstallsAreDropped(t *testing.T) {
	lf := &lock.File{Tools: map[string]lock.Tool{"kind": {Name: "kind", Bundle: "kind@v0.30.0"}}}
	p := dropLearnedInstalls(&Plan{Steps: []Step{{Command: "kube install kind"}, {Command: "kube install helm"}, {Command: "kind get clusters"}}}, lf)
	if len(p.Steps) != 2 || p.Steps[0].Command != "kube install helm" {
		t.Fatalf("got %v", p.Steps)
	}
}

func TestPagersAreDropped(t *testing.T) {
	p := dropLearnedInstalls(&Plan{Steps: []Step{{Command: "kubectl exec demopod -- cat /etc/nginx/nginx.conf | less"},
		{Command: "kubectl get pods -A | more -R"}, {Command: "kubectl get pods | grep less"}}}, &lock.File{})
	want := "kubectl exec demopod -- cat /etc/nginx/nginx.conf\nkubectl get pods -A\nkubectl get pods | grep less"
	if planCommands(p) != want {
		t.Fatalf("got %q", planCommands(p))
	}
}

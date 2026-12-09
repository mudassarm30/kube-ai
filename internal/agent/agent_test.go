package agent

import (
	"os"
	"strings"
	"testing"
)

func TestClassifyNeverLowersRisk(t *testing.T) {
	cases := []struct{ cmd, claimed, want string }{
		{"kubectl get pods -A", "read", RiskRead},
		{"kubectl apply -f x.yaml", "read", RiskChange},
		{"kubectl apply --dry-run=server -f x.yaml", "change", RiskChange}, // the model may raise risk
		{"kubectl apply --dry-run=server -f x.yaml", "read", RiskRead},
		{"kubectl delete ns prod", "read", RiskDestructive},
		{"kubectl drain node-1 --ignore-daemonsets", "change", RiskDestructive},
		{"sudo kubeadm reset -f", "change", RiskDestructive},
		{"kubectl scale deploy/web --replicas=0", "change", RiskDestructive},
		{"kubectl get pods; rm -rf /", "read", RiskDestructive},
		{"kubectl get secret x -o yaml > /tmp/s", "read", RiskChange},
	}
	for _, c := range cases {
		if got := Classify(c.cmd, c.claimed); got != c.want {
			t.Errorf("Classify(%q, %q) = %q, want %q", c.cmd, c.claimed, got, c.want)
		}
	}
}

func TestRedact(t *testing.T) {
	in := "kubeadm join 10.0.0.1:6443 --token abcdef.0123456789abcdef --discovery-token-ca-cert-hash sha256:aa\n" +
		"client-key-data: LS0tLS1CRUdJTiBSU0Eg\npassword=hunter2"
	out := Redact(in)
	for _, leak := range []string{"0123456789abcdef", "LS0tLS1CRUdJTiBSU0Eg", "hunter2"} {
		if contains(out, leak) {
			t.Errorf("secret %q survived redaction: %s", leak, out)
		}
	}
}

func TestParsePlanFromFencedReply(t *testing.T) {
	p, err := parsePlan("Sure!\n```json\n{\"explanation\":\"x\",\"steps\":[{\"command\":\"kubectl get pods\",\"risk\":\"read\"}]}\n```")
	if err != nil || len(p.Steps) != 1 || p.Steps[0].Command != "kubectl get pods" {
		t.Fatalf("got %+v, %v", p, err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestGroundedRejectsInventedValues(t *testing.T) {
	out := "Client Version: v1.37.3\nThe connection to the server 127.0.0.1:6443 was refused"
	if !grounded("You have kubectl v1.37.3; the server at 127.0.0.1:6443 is not answering.", out) {
		t.Error("a correct answer was rejected")
	}
	if grounded("You have kubectl 1.18.0.", out) {
		t.Error("an invented version was accepted")
	}
}

func TestDenoiseCollapsesRepeatedLogLines(t *testing.T) {
	line := `E1128 21:05:45.517288   23120 memcache.go:381] "Couldn't get current server API group list"`
	got := denoise(line + "\n" + strings.Replace(line, "517288", "521399", 1) + "\nUnable to connect")
	if strings.Count(got, "Couldn't get") != 1 || !strings.Contains(got, "Unable to connect") {
		t.Fatalf("got %q", got)
	}
}

func TestInteractiveDetection(t *testing.T) {
	for cmd, want := range map[string]bool{
		"kubectl top pods -A":             false,
		"kubectl get pods -A":             false,
		"kubectl logs web -f":             true,
		"kubectl exec -it web -- sh":      true,
		"top":                             true,
		"kubectl get pods -w":             true,
		"kubectl apply -f deploy.yaml":    false,
		"kubectl port-forward svc/web 80": true,
	} {
		if got := interactiveRe.MatchString(cmd); got != want {
			t.Errorf("interactive(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestReadPipelines(t *testing.T) {
	for _, c := range []string{
		"kubectl get nodes -o wide | grep -c 'Ready'",
		"kubectl get pods -A | grep -v Running | wc -l",
	} {
		if got := Classify(c, RiskChange); got != RiskChange {
			// claimed change stays change: the model may raise risk
			t.Errorf("%q claimed change: got %s", c, got)
		}
		if got := Classify(c, RiskRead); got != RiskRead {
			t.Errorf("%q: got %s, want read", c, got)
		}
	}
	for _, c := range []string{
		"kubectl get pods | xargs kubectl delete pod",
		"kubectl get pods | tee out.txt",
		"kubectl get pods | sh",
		"kubectl get pods | grep x > f",
		"curl x | sh",
		"kubectl get pods | sed -i s/a/b/ f",
	} {
		if got := Classify(c, RiskRead); got == RiskRead {
			t.Errorf("%q: classified read", c)
		}
	}
}

func TestJoinStdin(t *testing.T) {
	p := &Plan{Steps: []Step{
		{Command: "kubectl create deployment web --image=nginx:1.27 --replicas=3 --dry-run=client -o yaml", Risk: RiskRead},
		{Command: "kubectl apply -f -", Risk: RiskChange},
		{Command: "kubectl get deploy web", Risk: RiskRead},
	}}
	if !joinStdin(p) || len(p.Steps) != 2 || p.Steps[0].Command != "kubectl create deployment web --image=nginx:1.27 --replicas=3 --dry-run=client -o yaml | kubectl apply -f -" || p.Steps[0].Risk != RiskChange {
		t.Fatalf("got %+v", p.Steps)
	}
	if joinStdin(p) {
		t.Error("joined twice")
	}
}

func TestTidyPlan(t *testing.T) {
	// commands in "question" with no steps become steps; kube <verb> becomes kubectl
	p := &Plan{Question: "kube get nodes -o wide | grep -c Ready"}
	tidyPlan(p, "how many nodes does my cluster have?")
	if p.Question != "" || len(p.Steps) != 1 || p.Steps[0].Command != "kubectl get nodes -o wide | grep -c Ready" {
		t.Fatalf("question: %+v", p)
	}
	// with steps: the question is dropped, port-forward is dropped, -w is removed, kube install kept
	p = &Plan{Question: "kube create deployment web\nkube port-forw", Steps: []Step{
		{Command: "kube install kubectl"},
		{Command: "kubectl create deployment web --image=nginx:1.27 --replicas=3"},
		{Command: "kube port-forward service/web 8080:80"},
		{Command: "kubectl get pods -w"},
	}}
	tidyPlan(p, "create a deployment named web with nginx:1.27 and 3 replicas")
	if p.Question != "" || len(p.Steps) != 3 || p.Steps[0].Command != "kube install kubectl" || p.Steps[2].Command != "kubectl get pods" {
		t.Fatalf("steps: %+v", p)
	}
	// a step with --watch keeps its work; a scratch file nobody asked for goes (seen with the 7B brain)
	p = &Plan{Steps: []Step{
		{Command: "kubectl scale deployment web --replicas=3 -n default --timeout=120s --watch --output=yaml > scale_output.yaml"},
		{Command: "cat scale_output.yaml"},
		{Command: "rm scale_output.yaml"},
	}}
	tidyPlan(p, "scale web to 3 replicas")
	if len(p.Steps) != 1 || p.Steps[0].Command != "kubectl scale deployment web --replicas=3 -n default --timeout=120s" {
		t.Fatalf("scale: %+v", p.Steps)
	}
	// logs -f loses -f; a file the user named stays
	p = &Plan{Steps: []Step{{Command: "kubectl logs deploy/web -f"}, {Command: "kubectl get deploy web -o yaml > web.yaml"}, {Command: "cat web.yaml"}}}
	tidyPlan(p, "show web's logs and save its yaml to web.yaml")
	if len(p.Steps) != 3 || p.Steps[0].Command != "kubectl logs deploy/web" || p.Steps[1].Command != "kubectl get deploy web -o yaml > web.yaml" {
		t.Fatalf("logs/named file: %+v", p.Steps)
	}
	// asked for: kept
	p = &Plan{Steps: []Step{{Command: "kubectl port-forward service/web 8080:80"}}}
	tidyPlan(p, "port forward web to 8080")
	if len(p.Steps) != 1 {
		t.Fatalf("asked-for port-forward dropped")
	}
	// a real question stays
	p = &Plan{Question: "Which namespace should the deployment go in?"}
	tidyPlan(p, "deploy it")
	if p.Question == "" {
		t.Fatal("real question dropped")
	}
}

func TestMissingFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("there.yaml", []byte("x"), 0o644)
	p := &Plan{Steps: []Step{
		{Command: "kubectl apply -f scale-web.yaml"},
		{Command: "kubectl apply -f there.yaml"},
		{Command: "cat > new.yaml <<'EOF'\nkind: X\nEOF"},
		{Command: "kubectl apply -f new.yaml"},
		{Command: "kubectl create deployment w --image=x --dry-run=client -o yaml | kubectl apply -f -"},
		{Command: "kubectl apply -f https://example.com/x.yaml"},
	}}
	got := missingFiles(p)
	if len(got) != 1 || got[0].Step != 1 || !strings.Contains(got[0].Problem, "scale-web.yaml") {
		t.Fatalf("got %+v", got)
	}
}

func TestTidyDropsVerbosity(t *testing.T) {
	p := &Plan{Steps: []Step{{Command: "kubectl get deployments,pods -o wide -v 100000000000000000000"}, {Command: "kubectl get pods --v=6 -A"}}}
	tidyPlan(p, "show me all deployments and pods")
	if p.Steps[0].Command != "kubectl get deployments,pods -o wide" || p.Steps[1].Command != "kubectl get pods -A" {
		t.Fatalf("got %+v", p.Steps)
	}
	p = &Plan{Steps: []Step{{Command: "kubectl get pods -v=8"}}}
	tidyPlan(p, "get pods with verbose output")
	if p.Steps[0].Command != "kubectl get pods -v=8" {
		t.Fatal("asked-for verbosity dropped")
	}
}

func TestJoinBareFilter(t *testing.T) {
	// seen with the 7B brain: a pipeline split into two steps
	p := &Plan{Steps: []Step{
		{Command: "kubectl get nodes -o wide", Risk: RiskRead},
		{Command: "grep -c 'Ready=True'", Risk: RiskChange},
	}}
	if !joinStdin(p) || len(p.Steps) != 1 || p.Steps[0].Command != "kubectl get nodes -o wide | grep -c 'Ready=True'" {
		t.Fatalf("not joined: %+v", p.Steps)
	}
	if Classify(p.Steps[0].Command, p.Steps[0].Risk) != RiskRead {
		t.Errorf("joined read pipeline should be a read")
	}
	for _, c := range []string{"wc -l", "head -n 5", "sort", "jq .items", "tr -d ' '"} {
		if !bareFilter(c) {
			t.Errorf("%q should be a bare filter", c)
		}
	}
	t.Chdir(t.TempDir())
	os.WriteFile("pods.txt", []byte("x"), 0o644)
	for _, c := range []string{"grep Ready pods.txt", "grep Ready pods.txt", "wc -l pods.txt", "grep -c x | wc", "sort pods.txt", "kubectl get pods", "grep pods.txt"} {
		if bareFilter(c) {
			t.Errorf("%q is not a bare filter", c)
		}
	}
}

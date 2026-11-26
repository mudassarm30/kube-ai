package agent

import "testing"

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

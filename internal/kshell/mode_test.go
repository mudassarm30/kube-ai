package kshell

import "testing"

func TestRoute(t *testing.T) {
	cases := []struct {
		line      string
		shellMode bool
		act       action
		text      string
	}{
		{"show me every pod that is not running", false, askKube, "show me every pod that is not running"},
		{"  scale web to 5 replicas ", false, askKube, "scale web to 5 replicas"},
		{"!kubectl get pods -A", false, runShell, "kubectl get pods -A"},
		{"! ls -la | grep yaml", false, runShell, "ls -la | grep yaml"},
		{"!", false, toggleMode, ""},
		{" ! ", true, toggleMode, ""},
		{"ls -la", true, runShell, "ls -la"},
		{"!ls", true, runShell, "ls"},
		{`kube install helm`, false, runShell, "kube install helm"},
		{`kube "what is a configmap"`, false, runShell, `kube "what is a configmap"`},
		{"cd /tmp", false, runShell, "cd /tmp"},
		{"exit", false, runShell, "exit"},
		{"quit", false, runShell, "exit"},
		{"help", false, showHelp, ""},
		{"help", true, runShell, "help"},
		{"   ", false, nothing, ""},
		{"kubernetes vs docker swarm?", false, askKube, "kubernetes vs docker swarm?"},
	}
	for _, c := range cases {
		act, text := route(c.line, c.shellMode)
		if act != c.act || text != c.text {
			t.Errorf("route(%q, shell=%v) = %v %q, want %v %q", c.line, c.shellMode, act, text, c.act, c.text)
		}
	}
}

func TestAskScriptQuotes(t *testing.T) {
	for in, want := range map[string]string{
		"what is a pod": "kube 'what is a pod'",
	} {
		if got := askScript(in); got != want {
			t.Errorf("askScript(%q) = %s, want %s", in, got, want)
		}
	}
	// the prompt reaches kube as one argument, unexpanded
	code, err := RunScript("set -- "+askScript("it's $HOME; `id`")[5:]+`; [ "$#" = 1 ] && [ "$1" = 'it'\''s $HOME; `+"`id`"+`' ]`, nil, nil, nil)
	if err != nil || code != 0 {
		t.Errorf("prompt not passed as one literal argument: code %d err %v", code, err)
	}
}

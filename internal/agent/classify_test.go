package agent

import "testing"

func TestClassifyPrompt(t *testing.T) {
	inv := demoInventory(t)
	for prompt, want := range map[string]string{
		"What configMaps?":                 AboutConcept, // the user's own: they wanted the concept
		"what is a configmap":              AboutConcept,
		"What are taints and tolerations?": AboutConcept,
		"explain the difference between a deployment and a statefulset": AboutConcept,
		"difference between a service and an ingress":                   AboutConcept,
		"why would a pod be stuck in pending?":                          AboutConcept, // "a pod": in general
		"why are my pods pending?":                                      AboutCluster,
		"why do we need readiness probes?":                              AboutConcept,
		"how do I restart nginx in demopod?":                            AboutConcept,
		"how does the scheduler work":                                   AboutConcept,
		"is it better to use helm or kustomize?":                        AboutConcept,
		"which configmaps do I have?":                                   AboutCluster,
		"show all pods":                                                 AboutCluster,
		"list my contexts":                                              AboutCluster,
		"please restart the nginx server in the demopod":                AboutCluster,
		"deploy nginx with 3 replicas":                                  AboutCluster,
		"what pods are running?":                                        AboutCluster,
		"what is demopod?":                                              AboutCluster, // names an object on the cluster
		"why is web crashing":                                           AboutCluster,
		"what version of kubectl do I have?":                            AboutCluster,
		"is there a cluster?":                                           AboutCluster,
		"nginx config inside demopod":                                   "",
	} {
		if got := classifyPrompt(prompt, inv); got != want {
			t.Errorf("classifyPrompt(%q) = %q, want %q", prompt, got, want)
		}
	}
}

func TestSalvageAnswer(t *testing.T) {
	cut := "{\n  \"answer\": \"Use `kubectl exec` to run \\\"nginx -t\\\" first.\\nThen reload it with `nginx -s rel"
	if got := salvageAnswer(cut); got != "Use `kubectl exec` to run \"nginx -t\" first." {
		t.Errorf("got %q", got)
	}
	if salvageAnswer(`{"steps":[]}`) != "" {
		t.Error("salvaged an answer from nothing")
	}
}

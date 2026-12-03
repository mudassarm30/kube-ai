//go:build eval

package agent

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/mudassarm30/kube-ai/internal/llm"
	"github.com/mudassarm30/kube-ai/internal/localmodel"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/osshell"
)

func TestEvalBrains(t *testing.T) {
	inv, _ := parseInventory([]byte(userCluster))
	lf := &lock.File{Tools: map[string]lock.Tool{"kubectl": {Name: "kubectl", Version: "v1.34.1"}}}
	prompts := []string{
		"please restart the nginx server in the demopod",
		"restart nginx in the pod demopod",
		"copy the file ./nginx.conf to the demopod container at /etc/nginx folder",
		"show me the nginx config inside demopod",
		"deploy nginx with 3 replicas and expose it on port 80",
	}
	for _, tier := range []string{os.Getenv("TIER")} {
		srv, err := localmodel.EnsureChat(tier)
		if err != nil {
			t.Fatal(err)
		}
		m := llm.NewOpenAIForTest(srv.BaseURL(), srv.Model, tier)
		system := systemPrompt(lf, osshell.Detect(), []Need{{Name: "kubectl"}}, m.Budget())
		for _, p := range prompts {
			user := userPrompt(p, nil, m.Budget(), "context minikube, server v1.34.0", inv.Facts(p))
			start := time.Now()
			reply, err := m.Complete(context.Background(), llm.Request{System: system, User: user, Schema: PlanSchema, MaxTokens: 1024})
			if err != nil {
				t.Fatal(err)
			}
			plan, _ := parsePlan(reply)
			issues := inv.Check(plan)
			fmt.Printf("[%s %4.1fs] %s\n", tier, time.Since(start).Seconds(), p)
			for _, s := range plan.Steps {
				fmt.Printf("      %s\n", s.Command)
			}
			if len(issues) > 0 {
				fmt.Printf("      !! %s\n", issues[0].Problem)
			}
		}
		localmodel.Stop("chat")
	}
}

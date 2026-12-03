//go:build eval

package agent

import (
	"context"
	"fmt"
	"os"
	"strings"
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
		"What configMaps?",
		"what is a configmap",
		"explain the difference between a deployment and a statefulset",
		"why would a pod be stuck in pending?",
		"which configmaps do I have?",
		"show all pods",
		"how do I restart nginx in demopod?",
		"please restart the nginx server in the demopod",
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
			schema := PlanSchema
			if classifyPrompt(p, inv) == AboutConcept {
				schema = AnswerSchema
				user += "\n\nThis is a question about concepts or how to do something. Reply with \"answer\" only; nothing is run."
			}
			start := time.Now()
			reply, err := m.Complete(context.Background(), llm.Request{System: system, User: user, Schema: schema, MaxTokens: 2048})
			if err != nil {
				t.Fatal(err)
			}
			plan := &Plan{}
			if err := learnDecode(reply, plan); err != nil {
				fmt.Printf("[%s] %s  => unparsable reply: %.200s\n", tier, p, reply)
				continue
			}
			if schema["properties"].(map[string]any)["steps"] == nil {
				plan.About = AboutConcept
			}
			issues := inv.Check(plan)
			fmt.Printf("[%s %4.1fs] %s  => about=%s\n", tier, time.Since(start).Seconds(), p, plan.About)
			if plan.Answer != "" {
				a := plan.Answer
				if len(a) > 400 {
					a = a[:400] + "…"
				}
				fmt.Printf("      answer: %s\n", strings.ReplaceAll(a, "\n", "\n              "))
			}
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

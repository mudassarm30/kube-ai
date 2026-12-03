package config

import (
	"os"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

func TestKeysStayWithTheirProvider(t *testing.T) {
	t.Setenv("KUBE_AI_HOME", t.TempDir())
	for _, v := range []string{"KUBE_AI_API_KEY", "ANTHROPIC_API_KEY", "GROQ_API_KEY"} {
		t.Setenv(v, "")
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	// a key stored by kube 0.1.6 and earlier (one file) is still the Anthropic key
	if err := os.WriteFile(paths.Secrets(), []byte("sk-ant-old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	anth := &Config{Model: Model{Provider: ProviderAnthropic, KeyEnv: "ANTHROPIC_API_KEY"}}
	groq := &Config{Model: Model{Provider: ProviderOpenAI, BaseURL: "https://api.groq.com/openai/v1", KeyEnv: "GROQ_API_KEY"}}
	if anth.APIKey() != "sk-ant-old" {
		t.Errorf("the old stored key is lost: %q", anth.APIKey())
	}
	if k := groq.APIKey(); k != "" {
		t.Fatalf("the Anthropic key would be sent to Groq: %q", k)
	}
	if _, err := groq.SaveAPIKey("gsk-1"); err != nil {
		t.Fatal(err)
	}
	if groq.APIKey() != "gsk-1" || anth.APIKey() != "sk-ant-old" {
		t.Errorf("keys mixed up: groq=%q anthropic=%q", groq.APIKey(), anth.APIKey())
	}
	if _, err := (&Config{}).SaveAPIKey("x"); err == nil {
		t.Error("a key was stored with no provider chosen")
	}
}

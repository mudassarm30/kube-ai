package llm

import "sort"

// Preset is a well-known provider that speaks the OpenAI-compatible chat API:
// `kube model use <name> --model <model>` fills in its address and key variable.
type Preset struct {
	BaseURL string
	KeyEnv  string // "" for local servers that need no key
	Example string // a model name to show in help
}

var Presets = map[string]Preset{
	"openai":     {"https://api.openai.com/v1", "OPENAI_API_KEY", "gpt-5-mini"},
	"gemini":     {"https://generativelanguage.googleapis.com/v1beta/openai", "GEMINI_API_KEY", "gemini-2.5-flash"},
	"groq":       {"https://api.groq.com/openai/v1", "GROQ_API_KEY", "llama-3.3-70b-versatile"},
	"openrouter": {"https://openrouter.ai/api/v1", "OPENROUTER_API_KEY", "anthropic/claude-haiku-5.5"},
	"deepseek":   {"https://api.deepseek.com/v1", "DEEPSEEK_API_KEY", "deepseek-chat"},
	"mistral":    {"https://api.mistral.ai/v1", "MISTRAL_API_KEY", "mistral-small-latest"},
	"xai":        {"https://api.x.ai/v1", "XAI_API_KEY", "grok-3-mini"},
	"together":   {"https://api.together.xyz/v1", "TOGETHER_API_KEY", "Qwen/Qwen2.5-Coder-32B-Instruct"},
	"ollama":     {"http://localhost:11434/v1", "", "qwen2.5-coder:7b"},
	"lmstudio":   {"http://localhost:1234/v1", "", "qwen2.5-coder-7b-instruct"},
}

// PresetNames lists the presets, sorted.
func PresetNames() []string {
	var out []string
	for n := range Presets {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

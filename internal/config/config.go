// Package config holds the model settings. The API key itself is never written here.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

const (
	ProviderAuto      = "" // default: the built-in brain when it is installed
	ProviderNone      = "none"
	ProviderLocal     = "local" // the built-in model: llama.cpp server + a small GGUF, pulled with `kube model pull`
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai" // any OpenAI-compatible endpoint: Ollama, llama.cpp server, vLLM, OpenAI
)

type Model struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	BaseURL  string `json:"baseUrl,omitempty"`
	// KeyEnv names the environment variable that holds the key, if the key comes from the environment.
	KeyEnv string `json:"keyEnv,omitempty"`
}

type Config struct {
	Model Model `json:"model"`
	// Verbose shows every detail (URLs, checksums, paths, timings) instead of one status line.
	Verbose bool `json:"verbose,omitempty"`
	// TrustedHosts are extra hosts the user allows tool downloads from (kube trust add).
	TrustedHosts []string `json:"trustedHosts,omitempty"`
}

func Load() (*Config, error) {
	c := &Config{Model: Model{Provider: ProviderAuto}}
	b, err := os.ReadFile(paths.ConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) Save() error {
	if err := paths.Ensure(); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(paths.ConfigFile(), b, 0o600)
}

// APIKey resolves the key: the configured env var, KUBE_AI_API_KEY, then the
// credentials file (mode 0600). An OS keychain backend is planned.
func (c *Config) APIKey() string {
	for _, name := range []string{c.Model.KeyEnv, "KUBE_AI_API_KEY"} {
		if name != "" {
			if v := os.Getenv(name); v != "" {
				return v
			}
		}
	}
	b, err := os.ReadFile(paths.Secrets())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func SaveAPIKey(key string) error {
	if err := paths.Ensure(); err != nil {
		return err
	}
	return os.WriteFile(paths.Secrets(), []byte(strings.TrimSpace(key)+"\n"), 0o600)
}

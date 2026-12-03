// Package config holds the model settings. The API key itself is never written here.
package config

import (
	"encoding/json"
	"errors"
	"net/url"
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

// KeyName names the provider a stored key belongs to: "anthropic", or the host of an
// OpenAI-compatible endpoint (api.groq.com, ...). Keys are stored per provider, so a key
// is only ever sent to the provider it was saved for. "" means no key applies.
func (c *Config) KeyName() string {
	switch c.Model.Provider {
	case ProviderAnthropic:
		return "anthropic"
	case ProviderOpenAI:
		u, err := url.Parse(c.Model.BaseURL)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		return strings.ToLower(u.Hostname())
	}
	return ""
}

// KeyFile is where the current provider's key is stored (mode 0600).
func (c *Config) KeyFile() string {
	if n := c.KeyName(); n != "" {
		return paths.Secrets() + "-" + n
	}
	return ""
}

// APIKey resolves the key: the configured env var, KUBE_AI_API_KEY, then the key stored
// for this provider. An OS keychain backend is planned.
func (c *Config) APIKey() string {
	for _, name := range []string{c.Model.KeyEnv, "KUBE_AI_API_KEY"} {
		if name != "" {
			if v := os.Getenv(name); v != "" {
				return v
			}
		}
	}
	files := []string{c.KeyFile()}
	if c.Model.Provider == ProviderAnthropic {
		files = append(files, paths.Secrets()) // stored by kube 0.1.6 and earlier, which only kept one key
	}
	for _, f := range files {
		if f == "" {
			continue
		}
		if b, err := os.ReadFile(f); err == nil {
			if k := strings.TrimSpace(string(b)); k != "" {
				return k
			}
		}
	}
	return ""
}

// SaveAPIKey stores the key for the current provider.
func (c *Config) SaveAPIKey(key string) (string, error) {
	f := c.KeyFile()
	if f == "" {
		return "", errors.New("choose a provider first, e.g. kube model use anthropic --model haiku")
	}
	if err := paths.Ensure(); err != nil {
		return "", err
	}
	return f, os.WriteFile(f, []byte(strings.TrimSpace(key)+"\n"), 0o600)
}

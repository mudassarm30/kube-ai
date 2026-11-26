// Package llm is the one interface kube talks to, whichever model sits behind it.
package llm

import (
	"context"
	"errors"

	"github.com/kube-ai/kube/internal/config"
)

type Provider interface {
	// Complete sends one system prompt and one user message and returns the text reply.
	Complete(ctx context.Context, system, user string) (string, error)
	Name() string
	// Remote reports whether prompts leave this machine (then secrets are redacted first).
	Remote() bool
}

var ErrNoModel = errors.New("no model configured")

func New(c *config.Config) (Provider, error) {
	switch c.Model.Provider {
	case config.ProviderAnthropic:
		key := c.APIKey()
		if key == "" {
			return nil, errors.New("anthropic: no API key (set ANTHROPIC_API_KEY or KUBE_AI_API_KEY, or run `kube model key`)")
		}
		return newAnthropic(key, c.Model.Model), nil
	case config.ProviderOpenAI:
		return newOpenAI(c.Model.BaseURL, c.APIKey(), c.Model.Model), nil
	default:
		return nil, ErrNoModel
	}
}

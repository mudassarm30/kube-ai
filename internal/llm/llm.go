// Package llm is the one interface kube talks to, whichever model sits behind it:
// the built-in local model, Anthropic, or any OpenAI-compatible endpoint.
package llm

import (
	"context"
	"errors"

	"github.com/mudassarm30/kube-ai/internal/config"
	"github.com/mudassarm30/kube-ai/internal/localmodel"
)

// Request is one model call. Schema, when set, constrains the reply to JSON of
// that shape: grammar-constrained decoding on the local model, structured outputs
// on Anthropic, response_format on OpenAI-compatible servers.
type Request struct {
	System    string
	User      string
	Schema    map[string]any
	MaxTokens int
	// Fast asks for the quickest answer the provider offers (small routing and summary calls).
	Fast bool
}

// Budget is how much bundle knowledge a model is given per prompt. A small local
// model is fastest and most accurate with a few short, highly relevant concepts;
// a large hosted model can read far more.
type Budget struct {
	Concepts        int  // top-k concepts from the OKF index
	CharsPerConcept int  // each concept body is cut to this
	ToolOverviews   bool // include every installed tool's command list in the system prompt
	Summarize       bool // ask for a summary after running (skipped on small local models unless a step failed)
}

type Provider interface {
	Complete(ctx context.Context, r Request) (string, error)
	Name() string
	// Remote reports whether prompts leave this machine (then secrets are redacted first).
	Remote() bool
	Budget() Budget
}

var ErrNoModel = errors.New("no model configured")

var (
	SmallBudget  = Budget{Concepts: 4, CharsPerConcept: 1500, ToolOverviews: false, Summarize: false}
	MediumBudget = Budget{Concepts: 6, CharsPerConcept: 3000, ToolOverviews: true, Summarize: false}
	LargeBudget  = Budget{Concepts: 10, CharsPerConcept: 6000, ToolOverviews: true, Summarize: true}
)

func New(c *config.Config) (Provider, error) {
	switch c.Model.Provider {
	case config.ProviderAuto:
		if _, ok := localmodel.HasBrain(); ok {
			return newLocal(c.Model.Model)
		}
		return nil, ErrNoModel
	case config.ProviderLocal:
		return newLocal(c.Model.Model)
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

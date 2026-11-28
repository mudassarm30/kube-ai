package llm

import (
	"github.com/kube-ai/kube/internal/localmodel"
)

// newLocal returns the built-in local model: llama.cpp's server, started by kube
// on demand on 127.0.0.1, with a small model pulled by `kube model pull`.
func newLocal(tier string) (Provider, error) {
	srv, err := localmodel.EnsureChat(tier)
	if err != nil {
		return nil, err
	}
	p := newOpenAI(srv.BaseURL(), "", srv.Model)
	p.budget = SmallBudget
	p.extra = map[string]any{"cache_prompt": true} // reuse the KV cache for the shared system-prompt prefix
	return &localProvider{openAIProvider: p, tier: srv.Tier}, nil
}

type localProvider struct {
	*openAIProvider
	tier string
}

func (p *localProvider) Name() string { return "local/" + p.tier + " (" + p.model + ")" }

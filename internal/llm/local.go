package llm

import (
	"context"
	"sync"

	"github.com/mudassarm30/kube-ai/internal/localmodel"
)

// newLocal returns the built-in brain: llama.cpp's server with a small model,
// started by kube on 127.0.0.1 the first time a prompt actually needs it.
func newLocal(tier string) (Provider, error) {
	if _, ok := localmodel.HasBrain(); !ok {
		return nil, localmodel.ErrNotPulled
	}
	if tier == "" {
		tier, _ = localmodel.HasBrain()
		for _, t := range []string{"medium", "small"} {
			if m, _ := localmodel.Find(t); localmodel.Installed(m) {
				tier = t
				break
			}
		}
	}
	m, _ := localmodel.Find(tier)
	return &localProvider{tier: tier, model: m.File}, nil
}

type localProvider struct {
	tier, model string
	once        sync.Once
	inner       *openAIProvider
	err         error
}

func (p *localProvider) Name() string   { return "built-in " + p.tier + " brain" }
func (p *localProvider) Remote() bool   { return false }
func (p *localProvider) Budget() Budget { return SmallBudget }

func (p *localProvider) Complete(ctx context.Context, r Request) (string, error) {
	p.once.Do(func() {
		srv, err := localmodel.EnsureChat(p.tier)
		if err != nil {
			p.err = err
			return
		}
		p.inner = newOpenAI(srv.BaseURL(), "", srv.Model)
		p.inner.budget = SmallBudget
		p.inner.extra = map[string]any{"cache_prompt": true} // reuse the KV cache for the shared system-prompt prefix
	})
	if p.err != nil {
		return "", p.err
	}
	return p.inner.Complete(ctx, r)
}

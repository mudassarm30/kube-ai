package llm

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const DefaultAnthropicModel = "claude-opus-5-5"

type anthropicProvider struct {
	client anthropic.Client
	model  string
}

func newAnthropic(key, model string) *anthropicProvider {
	if model == "" {
		model = DefaultAnthropicModel
	}
	return &anthropicProvider{client: anthropic.NewClient(option.WithAPIKey(key)), model: model}
}

func (p *anthropicProvider) Name() string   { return "anthropic/" + p.model }
func (p *anthropicProvider) Remote() bool   { return true }
func (p *anthropicProvider) Budget() Budget { return LargeBudget }

func (p *anthropicProvider) Complete(ctx context.Context, r Request) (string, error) {
	maxTokens := int64(r.MaxTokens)
	if maxTokens == 0 {
		maxTokens = 16000
	}
	effort := anthropic.BetaOutputConfigEffortMedium
	if r.Fast {
		effort = anthropic.BetaOutputConfigEffortLow
	}
	out := anthropic.BetaOutputConfigParam{Effort: effort}
	if r.Schema != nil {
		out.Format = anthropic.BetaJSONOutputFormatParam{Schema: r.Schema}
	}
	params := anthropic.BetaMessageNewParams{
		Model:     p.model,
		MaxTokens: maxTokens,
		// The system prompt is stable between prompts, so it is cached: repeat prompts start faster and cost less.
		System: []anthropic.BetaTextBlockParam{{Text: r.System, CacheControl: anthropic.NewBetaCacheControlEphemeralParam()}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(r.User)),
		},
		OutputConfig: out,
		// If the model declines on policy grounds, the API retries on a fallback model in the same call.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
	msg, err := p.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return "", err
	}
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("the model declined this request")
	}
	var b strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String(), nil
}

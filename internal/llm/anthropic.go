package llm

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const DefaultAnthropicModel = "claude-opus-5-5"

// anthropicAliases: short names for `kube model use anthropic --model <name>`.
var anthropicAliases = map[string]string{
	"haiku":  "claude-haiku-5-5", // small, fast and cheap: a good everyday brain for kube
	"sonnet": "claude-sonnet-5-5",
	"opus":   "claude-opus-5-5",
}

// ResolveAnthropicModel turns a short name (haiku, sonnet, opus) into its model ID.
func ResolveAnthropicModel(name string) string {
	if id, ok := anthropicAliases[strings.ToLower(strings.TrimSpace(name))]; ok {
		return id
	}
	return name
}

// fallbackModels are the models that take the server-side refusal fallback
// (a policy decline is re-served by another model in the same call). Others,
// such as Claude Haiku 5.5, reject the parameter, so it is only sent to these.
var fallbackModels = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true, "claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
}

type anthropicProvider struct {
	client anthropic.Client
	model  string
}

func newAnthropic(key, model string) *anthropicProvider {
	if model == "" {
		model = DefaultAnthropicModel
	}
	model = ResolveAnthropicModel(model)
	return &anthropicProvider{client: anthropic.NewClient(option.WithAPIKey(key)), model: model}
}

func (p *anthropicProvider) Name() string   { return "anthropic/" + p.model }
func (p *anthropicProvider) Remote() bool   { return true }
func (p *anthropicProvider) Budget() Budget { return LargeBudget }

func (p *anthropicProvider) Complete(ctx context.Context, r Request) (string, error) {
	msg, err := p.client.Beta.Messages.New(ctx, p.params(r))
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

func (p *anthropicProvider) params(r Request) anthropic.BetaMessageNewParams {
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
	}
	if fallbackModels[p.model] {
		// If the model declines on policy grounds, the API retries on a fallback model in the same call.
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	return params
}

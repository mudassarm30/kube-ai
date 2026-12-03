package llm

import (
	"context"
	"errors"
	"sort"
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
	switch msg.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", errors.New("the model declined this request")
	case anthropic.BetaStopReasonMaxTokens:
		return "", errors.New("the model's reply was cut off (it reached the token limit)")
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
	// The model thinks before it answers, and thinking counts against max_tokens: the small
	// limits kube sets for the local brain would cut a hosted model off. Only what is used is billed.
	maxTokens := max(int64(r.MaxTokens), 16000)
	effort := anthropic.BetaOutputConfigEffortMedium
	if r.Fast {
		effort = anthropic.BetaOutputConfigEffortLow
	}
	out := anthropic.BetaOutputConfigParam{Effort: effort}
	if r.Schema != nil {
		out.Format = anthropic.BetaJSONOutputFormatParam{Schema: APISchema(r.Schema)}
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

// unsupportedSchemaKeys are JSON Schema keywords the API's structured outputs reject.
// kube's schemas use them to keep the local brain's answers short (its grammar enforces
// them); for the API they are dropped, and the prompts still ask for brief answers.
var unsupportedSchemaKeys = map[string]bool{
	"maxItems": true, "minItems": true, "uniqueItems": true,
	"maxLength": true, "minLength": true, "pattern": true,
	"minimum": true, "maximum": true, "exclusiveMinimum": true, "exclusiveMaximum": true, "multipleOf": true,
}

// APISchema returns a copy of a schema that hosted structured outputs accept (Anthropic's,
// and the strict modes of OpenAI-compatible providers): unsupported keywords are removed,
// and every object gets additionalProperties: false and lists all its properties as required.
func APISchema(schema map[string]any) map[string]any {
	out, _ := apiSchema(schema).(map[string]any)
	return out
}

// StrictSchema is APISchema, named for the OpenAI-compatible strict mode.
func StrictSchema(schema map[string]any) map[string]any { return APISchema(schema) }

func apiSchema(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t)+1)
		for k, val := range t {
			if unsupportedSchemaKeys[k] {
				continue
			}
			if k == "properties" { // property names are not keywords
				props := map[string]any{}
				if m, ok := val.(map[string]any); ok {
					for name, p := range m {
						props[name] = apiSchema(p)
					}
				}
				out[k] = props
				continue
			}
			out[k] = apiSchema(val)
		}
		if out["type"] == "object" {
			out["additionalProperties"] = false
			if props, ok := out["properties"].(map[string]any); ok { // strict modes want every property required
				req := make([]string, 0, len(props))
				for name := range props {
					req = append(req, name)
				}
				sort.Strings(req)
				out["required"] = req
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = apiSchema(x)
		}
		return out
	case []map[string]any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = apiSchema(x)
		}
		return out
	default:
		return v
	}
}

package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// openAIProvider speaks the OpenAI-compatible chat API: OpenAI itself, and local
// runtimes such as Ollama, llama.cpp's llama-server, vLLM and LM Studio.
type openAIProvider struct {
	base, key, model string
	budget           Budget
	extra            map[string]any // provider-specific request fields
	http             *http.Client
	mu               sync.Mutex
	quirks           quirks // what this provider turned out to accept
	treatAsRemote    bool   // tests: a server on 127.0.0.1 standing in for a hosted provider
}

const DefaultLocalURL = "http://localhost:11434/v1" // Ollama

func newOpenAI(base, key, model string) *openAIProvider {
	if base == "" {
		base = DefaultLocalURL
	}
	p := &openAIProvider{base: strings.TrimRight(base, "/"), key: key, model: model, http: &http.Client{Timeout: 10 * time.Minute}}
	p.budget = LargeBudget
	if !p.Remote() {
		p.budget = SmallBudget // a model on this machine is usually small: keep its prompts short
	}
	return p
}

func (p *openAIProvider) Name() string   { return "openai-compatible/" + p.model + " @ " + p.base }
func (p *openAIProvider) Budget() Budget { return p.budget }

func (p *openAIProvider) Remote() bool {
	if p.treatAsRemote {
		return true
	}
	u, err := url.Parse(p.base)
	if err != nil {
		return true
	}
	h := u.Hostname()
	return !(h == "localhost" || h == "127.0.0.1" || h == "::1")
}

// Request features that not every OpenAI-compatible provider accepts. kube starts with
// the strictest request and, when a provider rejects a feature (HTTP 400 naming it),
// steps down and remembers what works for this provider.
const (
	formatSchema = iota // response_format json_schema: the reply must match the schema
	formatJSON          // response_format json_object, with the schema in the prompt
	formatNone          // no response_format: the schema is only in the prompt
)

type quirks struct {
	format         int
	noTemperature  bool // reasoning models accept only their default temperature
	completionsKey bool // newer OpenAI models want max_completion_tokens, not max_tokens
	smallMax       bool // the provider caps output tokens below kube's hosted default
}

func (p *openAIProvider) Complete(ctx context.Context, r Request) (string, error) {
	p.mu.Lock()
	q := p.quirks
	p.mu.Unlock()
	for attempt := 0; ; attempt++ {
		status, raw, err := p.post(ctx, p.request(r, q))
		if err != nil {
			return "", err
		}
		if status == http.StatusOK {
			p.mu.Lock()
			p.quirks = q
			p.mu.Unlock()
			return p.reply(raw)
		}
		msg := strings.TrimSpace(string(raw))
		next, ok := adapt(q, status, msg, r.Schema != nil)
		if !ok || attempt >= 5 {
			return "", fmt.Errorf("%s: HTTP %d: %s", p.base, status, msg)
		}
		q = next
	}
}

// adapt steps down past the feature a 400 error names; ok is false when nothing is left to try.
func adapt(q quirks, status int, msg string, hasSchema bool) (quirks, bool) {
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return q, false
	}
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "temperature") && !q.noTemperature:
		q.noTemperature = true
	case strings.Contains(m, "max_tokens") && !q.smallMax && tooLargeRe.MatchString(m):
		q.smallMax = true
	case (strings.Contains(m, "max_completion_tokens") || strings.Contains(m, "max_tokens")) && !q.completionsKey:
		q.completionsKey = true
	case hasSchema && q.format < formatNone &&
		(strings.Contains(m, "response_format") || strings.Contains(m, "json_schema") || strings.Contains(m, "schema") ||
			strings.Contains(m, "json_object") || strings.Contains(m, "structured")):
		q.format++
	case hasSchema && q.format < formatNone && strings.Contains(m, "json"):
		q.format++
	default:
		return q, false
	}
	return q, true
}

var tooLargeRe = regexp.MustCompile(`too large|too big|exceed|maximum|at most|less than|<=|must be in|range`)

func (p *openAIProvider) request(r Request, q quirks) map[string]any {
	system := r.System
	if r.Schema != nil && q.format != formatSchema {
		b, _ := json.Marshal(r.Schema)
		system += "\n\nReply with only a JSON object, no other text, that matches this JSON Schema:\n" + string(b)
	}
	req := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": r.User},
		},
	}
	if !q.noTemperature {
		req["temperature"] = 0
	}
	maxTokens := r.MaxTokens
	if p.Remote() && maxTokens > 0 && !q.smallMax {
		maxTokens = max(maxTokens, 16000) // reasoning models spend tokens thinking first; only what is used is billed
	}
	if maxTokens > 0 {
		if q.completionsKey {
			req["max_completion_tokens"] = maxTokens
		} else {
			req["max_tokens"] = maxTokens
		}
	}
	if r.Schema != nil {
		switch q.format {
		case formatSchema:
			schema := r.Schema
			if p.Remote() {
				schema = StrictSchema(r.Schema) // hosted strict modes reject length limits; a local grammar enforces them
			}
			req["response_format"] = map[string]any{
				"type":        "json_schema",
				"json_schema": map[string]any{"name": "reply", "schema": schema, "strict": true},
			}
		case formatJSON:
			req["response_format"] = map[string]any{"type": "json_object"}
		}
	}
	for k, v := range p.extra {
		req[k] = v
	}
	return req
}

func (p *openAIProvider) post(ctx context.Context, req map[string]any) (int, []byte, error) {
	body, _ := json.Marshal(req)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		hreq.Header.Set("Authorization", "Bearer "+p.key)
	}
	resp, err := p.http.Do(hreq)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	return resp.StatusCode, raw, nil
}

func (p *openAIProvider) reply(raw []byte) (string, error) {
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content any    `json:"content"` // a string, or a list of parts on some providers
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("%s: unreadable response: %v", p.base, err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s: empty response", p.base)
	}
	c := out.Choices[0]
	if c.Message.Refusal != "" {
		return "", fmt.Errorf("the model declined this request: %s", c.Message.Refusal)
	}
	var text string
	switch v := c.Message.Content.(type) {
	case string:
		text = v
	case []any:
		for _, part := range v {
			if m, ok := part.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					text += t
				}
			}
		}
	}
	if strings.TrimSpace(text) == "" && c.FinishReason == "length" {
		return "", errors.New("the model's reply was cut off (it reached the token limit)")
	}
	return text, nil
}

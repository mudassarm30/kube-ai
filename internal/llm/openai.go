package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// openAIProvider speaks the OpenAI-compatible chat API: OpenAI itself, and local
// runtimes such as Ollama, llama.cpp's llama-server, vLLM and LM Studio.
type openAIProvider struct {
	base, key, model string
	budget           Budget
	extra            map[string]any // provider-specific request fields
	http             *http.Client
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
	u, err := url.Parse(p.base)
	if err != nil {
		return true
	}
	h := u.Hostname()
	return !(h == "localhost" || h == "127.0.0.1" || h == "::1")
}

func (p *openAIProvider) Complete(ctx context.Context, r Request) (string, error) {
	req := map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": r.System},
			{"role": "user", "content": r.User},
		},
		"temperature": 0,
	}
	if r.MaxTokens > 0 {
		req["max_tokens"] = r.MaxTokens
	}
	if r.Schema != nil {
		req["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "reply", "schema": r.Schema, "strict": true},
		}
	}
	for k, v := range p.extra {
		req[k] = v
	}
	body, _ := json.Marshal(req)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		hreq.Header.Set("Authorization", "Bearer "+p.key)
	}
	resp, err := p.http.Do(hreq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s: %s", p.base, resp.Status, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s: empty response", p.base)
	}
	return out.Choices[0].Message.Content, nil
}

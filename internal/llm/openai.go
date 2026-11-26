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

// openAIProvider speaks the OpenAI-compatible chat API, which local runtimes
// (Ollama, llama.cpp's llama-server, vLLM, LM Studio) all expose.
type openAIProvider struct {
	base, key, model string
	http             *http.Client
}

const DefaultLocalURL = "http://localhost:11434/v1" // Ollama

func newOpenAI(base, key, model string) *openAIProvider {
	if base == "" {
		base = DefaultLocalURL
	}
	return &openAIProvider{base: strings.TrimRight(base, "/"), key: key, model: model, http: &http.Client{Timeout: 10 * time.Minute}}
}

func (p *openAIProvider) Name() string { return "openai-compatible/" + p.model + " @ " + p.base }

func (p *openAIProvider) Remote() bool {
	u, err := url.Parse(p.base)
	if err != nil {
		return true
	}
	h := u.Hostname()
	return !(h == "localhost" || h == "127.0.0.1" || h == "::1")
}

func (p *openAIProvider) Complete(ctx context.Context, system, user string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature": 0,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		req.Header.Set("Authorization", "Bearer "+p.key)
	}
	resp, err := p.http.Do(req)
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

package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeProvider rejects request features the way real OpenAI-compatible providers do.
type fakeProvider struct {
	rejectSchema, rejectJSONMode, rejectTemperature, wantCompletionTokens, capTokens bool
	requests                                                                         []map[string]any
}

func (f *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &req)
	f.requests = append(f.requests, req)
	bad := func(msg string) { w.WriteHeader(400); w.Write([]byte(`{"error":{"message":"` + msg + `"}}`)) }
	rf, _ := req["response_format"].(map[string]any)
	switch {
	case f.rejectTemperature && req["temperature"] != nil:
		bad("Unsupported value: 'temperature' does not support 0 with this model.")
	case f.wantCompletionTokens && req["max_tokens"] != nil:
		bad("Unsupported parameter: 'max_tokens' is not supported with this model. Use 'max_completion_tokens' instead.")
	case f.capTokens && req["max_tokens"] != nil && req["max_tokens"].(float64) > 8192:
		bad("Invalid max_tokens value, the valid range of max_tokens is [1, 8192]")
	case f.rejectSchema && rf != nil && rf["type"] == "json_schema":
		bad("This response_format type is unavailable now")
	case f.rejectJSONMode && rf != nil:
		bad("response_format is not supported by this model")
	default:
		w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"answer\":\"ok\"}"}}]}`))
	}
}

func TestOpenAICompatibleAdaptsToTheProvider(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"answer": map[string]any{"type": "string", "maxLength": 600}}}
	cases := map[string]*fakeProvider{
		"openai reasoning model": {rejectTemperature: true, wantCompletionTokens: true},
		"deepseek":               {rejectSchema: true, capTokens: true},
		"no json modes at all":   {rejectSchema: true, rejectJSONMode: true},
		"everything accepted":    {},
	}
	for name, f := range cases {
		srv := httptest.NewServer(f)
		p := newOpenAI(srv.URL, "k", "m")
		p.treatAsRemote = true // stands in for a hosted provider: larger max_tokens, strict schema
		got, err := p.Complete(context.Background(), Request{System: "s", User: "u", Schema: schema, MaxTokens: 400})
		if err != nil || got != `{"answer":"ok"}` {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
		n := len(f.requests)
		// the second call reuses what worked: one request, no new errors
		if _, err := p.Complete(context.Background(), Request{System: "s", User: "u", Schema: schema, MaxTokens: 400}); err != nil || len(f.requests) != n+1 {
			t.Errorf("%s: what worked was not remembered (%d requests)", name, len(f.requests)-n)
		}
		last := f.requests[len(f.requests)-1]
		if rf, ok := last["response_format"].(map[string]any); ok && rf["type"] == "json_schema" {
			if b, _ := json.Marshal(rf); strings.Contains(string(b), "maxLength") {
				t.Errorf("%s: a hosted strict schema kept maxLength: %s", name, b)
			}
		}
		if f.rejectSchema {
			if sys := last["messages"].([]any)[0].(map[string]any)["content"].(string); !strings.Contains(sys, "JSON Schema") {
				t.Errorf("%s: the schema was not moved into the prompt", name)
			}
		}
		srv.Close()
	}
	// an unrelated error is returned, not retried forever
	f := &fakeProvider{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests = append(f.requests, nil)
		w.WriteHeader(401)
		w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer srv.Close()
	if _, err := newOpenAI(srv.URL, "k", "m").Complete(context.Background(), Request{Schema: schema}); err == nil || len(f.requests) != 1 {
		t.Errorf("401 should fail at once: %v after %d requests", err, len(f.requests))
	}
}

func TestStrictSchemaRequiresEveryProperty(t *testing.T) {
	s := StrictSchema(map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}, "b": map[string]any{"type": "string"}}, "required": []string{"a"}})
	if r, _ := json.Marshal(s["required"]); string(r) != `["a","b"]` {
		t.Errorf("required = %s", r)
	}
}

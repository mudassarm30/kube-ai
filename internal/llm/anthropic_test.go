package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnthropicParams(t *testing.T) {
	schema := map[string]any{"type": "object"}
	for _, c := range []struct {
		model, wantID string
		fallbacks     bool
	}{
		{"haiku", "claude-haiku-5-5", false},
		{"claude-haiku-5-5", "claude-haiku-5-5", false},
		{"", "claude-opus-5-5", true},
		{"sonnet", "claude-sonnet-5-5", true},
	} {
		p := newAnthropic("test-key", c.model)
		if p.model != c.wantID {
			t.Errorf("%q resolved to %q, want %q", c.model, p.model, c.wantID)
		}
		b, err := json.Marshal(p.params(Request{System: "s", User: "u", Schema: schema, Fast: true}))
		if err != nil {
			t.Fatal(err)
		}
		body := string(b)
		if got := strings.Contains(body, `"fallbacks"`); got != c.fallbacks {
			t.Errorf("%s: fallbacks sent = %v, want %v: %s", p.model, got, c.fallbacks, body)
		}
		for _, want := range []string{`"effort":"low"`, `"format"`, `"cache_control"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: request lacks %s: %s", p.model, want, body)
			}
		}
	}
}

func TestAPISchemaDropsUnsupportedKeywords(t *testing.T) {
	in := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"maxLength": map[string]any{"type": "string", "maxLength": 10}, // a property named like a keyword stays
			"steps": map[string]any{"type": "array", "maxItems": 8,
				"items": map[string]any{"type": "object", "properties": map[string]any{"n": map[string]any{"type": "integer", "minimum": 0}}}},
		},
	}
	out := APISchema(in)
	b, _ := json.Marshal(out)
	s := string(b)
	for _, bad := range []string{`"maxItems"`, `"minimum"`, `"maxLength":10`} {
		if strings.Contains(s, bad) {
			t.Errorf("%s survived: %s", bad, s)
		}
	}
	if !strings.Contains(s, `"maxLength":{"type":"string"}`) || strings.Count(s, `"additionalProperties":false`) != 2 {
		t.Errorf("unexpected schema: %s", s)
	}
	if _, ok := in["properties"].(map[string]any)["steps"].(map[string]any)["maxItems"]; !ok {
		t.Error("the original schema was changed")
	}
}

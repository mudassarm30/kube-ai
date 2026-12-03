package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/llm"
)

// Every schema kube sends must pass the API's structured-output rules once cleaned.
func TestSchemasAreAPICompatible(t *testing.T) {
	for name, s := range map[string]map[string]any{"plan": PlanSchema, "answer": answerSchema, "tools": toolsSchema, "manifest": ManifestSchema, "reply": AnswerSchema, "open": OpenSchema} {
		b, _ := json.Marshal(llm.APISchema(s))
		for _, bad := range []string{"maxItems", "minItems", "maxLength", "minLength", "minimum", "maximum", "pattern"} {
			if strings.Contains(string(b), `"`+bad+`"`) {
				t.Errorf("%s schema still has %s: %s", name, bad, b)
			}
		}
	}
}

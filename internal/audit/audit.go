// Package audit appends one JSON line per prompt, plan and executed command.
package audit

import (
	"encoding/json"
	"os"
	"time"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

type Entry struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // prompt | plan | exec | install
	Prompt  string    `json:"prompt,omitempty"`
	Command string    `json:"command,omitempty"`
	Risk    string    `json:"risk,omitempty"`
	Exit    *int      `json:"exit,omitempty"`
	Note    string    `json:"note,omitempty"`
}

func Write(e Entry) {
	e.At = time.Now().UTC()
	_ = paths.Ensure()
	f, err := os.OpenFile(paths.AuditLog(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, _ = f.Write(append(b, '\n'))
}

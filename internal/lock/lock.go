// Package lock records which binary version, and which knowledge bundle, each tool has.
// The rule the whole design rests on: a tool's bundle version always equals its binary version.
package lock

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

type Tool struct {
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Path        string    `json:"path"`
	SHA256      string    `json:"sha256,omitempty"`
	Bundle      string    `json:"bundle,omitempty"` // folder name under bundles/, e.g. kubeadm@v1.34.2
	Source      string    `json:"source"`           // "installed", "adopted" (found on PATH) or "agent" (source chosen by the model)
	Origin      string    `json:"origin,omitempty"` // download URL, for agent-installed tools
	Description string    `json:"description,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
}

type File struct {
	Tools map[string]Tool `json:"tools"`
}

func Load() (*File, error) {
	f := &File{Tools: map[string]Tool{}}
	b, err := os.ReadFile(paths.LockFile())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, err
	}
	if f.Tools == nil {
		f.Tools = map[string]Tool{}
	}
	return f, nil
}

func (f *File) Save() error {
	if err := paths.Ensure(); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	tmp := paths.LockFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, paths.LockFile())
}

func (f *File) Sorted() []Tool {
	out := make([]Tool, 0, len(f.Tools))
	for _, t := range f.Tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Package lessons is kube's memory of its own mistakes. When a plan is corrected
// (by the plan checker or after a command failed) kube writes a Lesson concept: what
// was asked, what was wrong, and what works instead. Lessons live in their own
// folder, bundles/_lessons, so they survive relearning or upgrading a tool, and are
// indexed like any bundle, so the next similar request finds them first.
package lessons

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/bundle"
	"github.com/mudassarm30/kube-ai/internal/paths"
)

// Folder is the lessons' folder name under the bundles directory.
const Folder = "_lessons"

type Lesson struct {
	Tool, Version string
	Title         string // e.g. "kind create cluster has no --nodes flag"
	Asked         string // the user's request
	Wrong         string // the command that was wrong, and why
	Works         string // the commands that worked or passed the check
}

// Record writes (or replaces) a lesson. It returns the folder to re-index.
func Record(l Lesson) (string, error) {
	dir := filepath.Join(paths.Bundles(), Folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	slug := bundle.Slug(l.Tool + "-" + l.Title)
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: kube.lessons.%s\ntype: Lesson\n", slug)
	fmt.Fprintf(&b, "title: %s\ndescription: %s\n", strconv.Quote(l.Title), strconv.Quote("Learned from a corrected plan: "+l.Asked))
	fmt.Fprintf(&b, "tool: %s\nversion: %s\n", l.Tool, l.Version)
	fmt.Fprintf(&b, "generated:\n  by: kube\n  at: %s\n---\n\n", time.Now().UTC().Format("2006-01-02"))
	fmt.Fprintf(&b, "# %s\n\n", l.Title)
	fmt.Fprintf(&b, "Asked: %s\n\n", l.Asked)
	fmt.Fprintf(&b, "Wrong: %s\n\n", l.Wrong)
	if l.Works != "" {
		fmt.Fprintf(&b, "What works instead:\n\n```sh\n%s\n```\n", strings.TrimSpace(l.Works))
	}
	return Folder, os.WriteFile(filepath.Join(dir, slug+".md"), []byte(b.String()), 0o644)
}

// Exists reports whether kube has recorded any lesson.
func Exists() bool {
	entries, err := os.ReadDir(filepath.Join(paths.Bundles(), Folder))
	return err == nil && len(entries) > 0
}

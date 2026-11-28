// Package skills ships kube's curated OKF Skills: short, exact procedures for the
// tasks people ask for most (a multi-node kind cluster, deploy and expose an app,
// debug a crashing pod, kubeadm init/join, Helm basics). A small local brain plans
// far better from a procedure than from raw documentation.
//
// When a tool is learned, its curated skills are added to its bundle, but only after
// every command in them for that tool passes the checker against that version's own
// --help. A skill that does not fit the installed version is left out.
package skills

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/check"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

//go:embed curated/*.md
var curated embed.FS

var (
	toolRe = regexp.MustCompile(`(?m)^tool:\s*(\S+)\s*$`)
	codeRe = regexp.MustCompile("`([^`\\n]+)`")
)

// Add copies the curated skills for t into its bundle folder and returns how many it added.
func Add(t lock.Tool) int {
	entries, err := curated.ReadDir("curated")
	if err != nil {
		return 0
	}
	lf := &lock.File{Tools: map[string]lock.Tool{t.Name: t}}
	dir := filepath.Join(paths.Bundles(), t.Bundle, "skills")
	added := 0
	for _, e := range entries {
		b, err := curated.ReadFile("curated/" + e.Name())
		if err != nil {
			continue
		}
		text := string(b)
		if m := toolRe.FindStringSubmatch(text); m == nil || m[1] != t.Name {
			continue
		}
		var cmds []string
		for _, m := range codeRe.FindAllStringSubmatch(text, -1) {
			c := m[1]
			if strings.HasPrefix(c, t.Name+" ") || strings.HasPrefix(c, "sudo "+t.Name+" ") {
				cmds = append(cmds, strings.ReplaceAll(strings.ReplaceAll(c, "<", ""), ">", ""))
			}
		}
		if issues := check.Commands(cmds, lf); len(issues) > 0 {
			ui.Detail("curated skill %s left out for %s %s: %s", e.Name(), t.Name, t.Version, issues[0])
			continue
		}
		// stamp the installed version: the skill was checked against exactly this one
		text = strings.Replace(text, "\ntool: "+t.Name+"\n", fmt.Sprintf("\ntool: %s\nversion: %s\ngenerated:\n  by: kube (curated, checked against %s %s --help)\n", t.Name, t.Version, t.Name, t.Version), 1)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return added
		}
		if os.WriteFile(filepath.Join(dir, "curated-"+e.Name()), []byte(text), 0o644) == nil {
			added++
		}
	}
	if added > 0 {
		ui.Detail("added %d curated skills to %s", added, t.Bundle)
	}
	return added
}

// Package check is kube's plan checker.
package check

// The plan checker: every command in a plan is checked against the --help pages in
// the tool's own OKF bundle (the exact installed version) before anything runs.
// A subcommand or flag the tool does not have is caught here, not by a failed run.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/bundle"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/paths"
)

// Issue is one thing in a plan that the tool's own documentation contradicts.
type Issue struct {
	Step    int
	Tool    string
	Command string // e.g. "kind create cluster"
	Problem string // e.g. `has no flag --nodes`
	Valid   string // the flags or subcommands that do exist
	HelpID  string // the reference concept to show the model
}

func (i Issue) String() string {
	s := fmt.Sprintf("step %d: `%s` %s", i.Step, i.Command, i.Problem)
	if i.Valid != "" {
		s += ". It accepts: " + i.Valid
	}
	return s
}

// kubectl's global flags, for bundles learned before kube read `kubectl options`.
var kubectlGlobals = strings.Fields("namespace n context cluster kubeconfig user server s token request-timeout v " +
	"insecure-skip-tls-verify as as-group as-uid certificate-authority client-certificate client-key cache-dir " +
	"match-server-version profile profile-output tls-server-name warnings-as-errors disable-compression log-flush-frequency")

var segmentSplit = regexp.MustCompile(`\|\||&&|[|;]`)

// Commands checks command lines against the learned bundles; Issue.Step is the
// 1-based index of the command.
func Commands(cmds []string, lf *lock.File) []Issue {
	var issues []Issue
	for i, c := range cmds {
		first := strings.Split(c, "\n")[0] // a here-document body is data, not a command
		for _, seg := range segmentSplit.Split(first, -1) {
			args := ShellFields(seg)
			for len(args) > 0 && (args[0] == "sudo" || strings.Contains(args[0], "=")) {
				args = args[1:]
			}
			if len(args) == 0 {
				continue
			}
			name := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
			t, ok := lf.Tools[name]
			if !ok || t.Bundle == "" {
				continue
			}
			if iss, bad := checkCommand(t, args[1:]); bad {
				iss.Step = i + 1
				issues = append(issues, iss)
			}
		}
	}
	return issues
}

func refPath(t lock.Tool, path []string) string {
	return filepath.Join(paths.Bundles(), t.Bundle, "reference", bundle.Slug(strings.Join(append([]string{t.Name}, path...), "-"))+".md")
}

func readHelp(t lock.Tool, path []string) (string, bool) {
	b, err := os.ReadFile(refPath(t, path))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func checkCommand(t lock.Tool, args []string) (Issue, bool) {
	help, ok := readHelp(t, nil)
	if !ok {
		return Issue{}, false
	}
	// walk down the subcommands
	var path []string
	rest := args
	for len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		subs := bundle.Subcommands(help)
		if len(subs) == 0 {
			break // reached a leaf: the remaining words are arguments
		}
		next := rest[0]
		if !hasString(subs, next) {
			if len(path) == 0 || !acceptsArgs(help, len(path)+1) {
				return Issue{Tool: t.Name, Command: strings.Join(append([]string{t.Name}, path...), " "),
					Problem: fmt.Sprintf("has no subcommand %q", next), Valid: strings.Join(subs, ", "),
					HelpID: "kube." + t.Name + ".ref." + bundle.Slug(strings.Join(path, "-"))}, true
			}
			break
		}
		h, ok := readHelp(t, append(path, next))
		if !ok {
			return Issue{}, false
		}
		path, help, rest = append(path, next), h, rest[1:]
	}
	long, short := bundle.Flags(help)
	if global, ok := readHelp(t, []string{"options"}); ok {
		gl, gs := bundle.Flags(global)
		merge(long, gl)
		merge(short, gs)
	} else if t.Name == "kubectl" {
		for _, f := range kubectlGlobals {
			if len(f) == 1 {
				short[f] = true
			} else {
				long[f] = true
			}
		}
	}
	long["help"], short["h"] = true, true
	cmd := strings.Join(append([]string{t.Name}, path...), " ")
	for _, a := range rest {
		if a == "--" {
			break // what follows belongs to another program (kubectl exec ... -- sh)
		}
		switch {
		case strings.HasPrefix(a, "--"):
			f := strings.SplitN(strings.TrimPrefix(a, "--"), "=", 2)[0]
			if f != "" && !long[f] {
				return Issue{Tool: t.Name, Command: cmd, Problem: "has no flag --" + f, Valid: flagList(long),
					HelpID: helpID(t.Name, path)}, true
			}
		case len(a) == 2 && a[0] == '-' && a[1] != '-':
			if !short[a[1:]] && !(a[1] >= '0' && a[1] <= '9') {
				return Issue{Tool: t.Name, Command: cmd, Problem: "has no flag " + a, Valid: flagList(long),
					HelpID: helpID(t.Name, path)}, true
			}
		}
	}
	return Issue{}, false
}

var usageBlockRe = regexp.MustCompile(`(?s)Usage:\s*\n(.*?)(\n\s*\n|$)`)

// acceptsArgs reports whether a command's usage shows positional arguments
// ("kubectl get TYPE NAME"); "kind create [flags]" takes none, so an unknown word
// after it is a mistyped subcommand.
func acceptsArgs(help string, pathWords int) bool {
	m := usageBlockRe.FindStringSubmatch(help)
	if m == nil {
		return true // unknown layout: do not guess
	}
	for _, line := range strings.Split(m[1], "\n") {
		if strings.Contains(line, "[command]") {
			continue
		}
		toks := strings.Fields(line)
		afterFlag := false
		for i, tk := range toks {
			if i < pathWords {
				continue // the command path itself
			}
			switch {
			case tk == "[flags]" || tk == "[options]":
			case strings.HasPrefix(tk, "-") || strings.HasPrefix(tk, "[-") || strings.HasPrefix(tk, "[(-"):
				afterFlag = !strings.Contains(tk, "=")
				continue
			case afterFlag:
			default:
				return true
			}
			afterFlag = false
		}
	}
	return false
}

func helpID(tool string, path []string) string {
	if len(path) == 0 {
		return "kube." + tool + ".ref.root"
	}
	return "kube." + tool + ".ref." + bundle.Slug(strings.Join(path, "-"))
}

func flagList(m map[string]bool) string {
	var out []string
	for f := range m {
		if f != "help" {
			out = append(out, "--"+f)
		}
	}
	sort.Strings(out)
	if len(out) > 40 {
		out = append(out[:40], "…")
	}
	return strings.Join(out, " ")
}

func merge(dst, src map[string]bool) {
	for k := range src {
		dst[k] = true
	}
}

func hasString(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ShellFields splits a command line into words, honouring quotes.
func ShellFields(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	inWord := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		case r == '<' || r == '>':
			// a redirection ends the command's own arguments
			if inWord {
				out = append(out, cur.String())
			}
			return out
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

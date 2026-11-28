package bundle

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mudassarm30/kube-ai/internal/fetch"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

type DocSource struct {
	RawBase string
	Refs    []string
	Pages   []string
}

type Spec struct {
	Tool        string
	Version     string
	Binary      string
	Description string
	Docs        *DocSource
	// Progress receives short status text ("reading the docs 2/6").
	Progress func(string)
}

func (s Spec) progress(format string, a ...any) {
	if s.Progress != nil {
		s.Progress(fmt.Sprintf(format, a...))
	}
}

const (
	maxDepth    = 3
	maxCommands = 400
)

var (
	sectionRe = regexp.MustCompile(`^[A-Za-z][A-Za-z ()/&,-]*Commands[^:]*:\s*$`)
	cmdLineRe = regexp.MustCompile(`^\s{2,4}([a-z0-9][a-z0-9-]*)\s{2,}(\S.*)$`)
)

// Build regenerates the bundle for one tool version and returns its folder name.
func Build(ctx context.Context, s Spec) (string, error) {
	name := FolderName(s.Tool, s.Version)
	dir := filepath.Join(paths.Bundles(), name)
	tmp := dir + ".building"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", err
	}

	cmds := crawl(ctx, s.Binary)
	var ids []string
	var top []string
	for _, c := range cmds {
		full := strings.Join(append([]string{s.Tool}, c.path...), " ")
		id := fmt.Sprintf("kube.%s.ref.%s", s.Tool, Slug(strings.Join(c.path, "-")))
		if len(c.path) == 0 {
			id = fmt.Sprintf("kube.%s.ref.root", s.Tool)
		}
		if len(c.path) == 1 {
			top = append(top, fmt.Sprintf("- `%s` - %s", full, c.short))
		}
		err := write(tmp, Concept{
			ID: id, Type: "Reference", Title: full, Description: firstNonEmpty(c.short, "Usage of "+full),
			Tool: s.Tool, Version: s.Version,
			Sources: []string{fmt.Sprintf("binary: %s --help (%s)", full, s.Version)},
			Body:    "# " + full + "\n\n```text\n" + strings.TrimSpace(c.help) + "\n```",
			Path:    filepath.Join("reference", Slug(strings.Join(append([]string{s.Tool}, c.path...), "-"))+".md"),
		})
		if err != nil {
			return "", err
		}
		ids = append(ids, id)
	}

	if s.Docs != nil {
		docIDs, err := buildDocs(ctx, tmp, s)
		if err != nil {
			ui.Detail("docs for %s: %v", s.Tool, err)
		}
		ids = append(ids, docIDs...)
	}

	agentID := fmt.Sprintf("kube.%s.agent", s.Tool)
	if err := write(tmp, Concept{
		ID: agentID, Type: "Agent", Title: s.Tool + " " + s.Version, Description: s.Description,
		Tool: s.Tool, Version: s.Version,
		Body: fmt.Sprintf("# %s %s\n\n%s.\n\nEverything in this bundle describes exactly %s %s, the version installed on this machine. "+
			"Prefer flags and subcommands documented here over anything remembered from other versions.\n\n## Commands\n\n%s\n",
			s.Tool, s.Version, s.Description, s.Tool, s.Version, strings.Join(top, "\n")),
		Path: "agent.md",
	}); err != nil {
		return "", err
	}

	index := fmt.Sprintf("# %s %s\n\n%d concepts.\n\n%s\n", s.Tool, s.Version, len(ids)+1, "- "+strings.Join(append([]string{agentID}, ids...), "\n- "))
	if err := write(tmp, Concept{ID: "kube." + s.Tool, Type: "Bundle", Title: s.Tool + " " + s.Version,
		Description: "Knowledge bundle for " + s.Tool + " " + s.Version, Tool: s.Tool, Version: s.Version, Body: index, Path: "index.md"}); err != nil {
		return "", err
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return "", err
	}
	return name, nil
}

type command struct {
	path  []string
	short string
	help  string
}

// crawl walks the cobra-style `--help` tree of a binary.
func crawl(ctx context.Context, bin string) []command {
	var (
		mu   sync.Mutex
		out  []command
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 8)
		seen = map[string]bool{}
	)
	var visit func(path []string, short string, depth int)
	visit = func(path []string, short string, depth int) {
		defer wg.Done()
		sem <- struct{}{}
		help := runHelp(ctx, bin, path)
		<-sem
		if help == "" {
			return
		}
		mu.Lock()
		if len(out) >= maxCommands {
			mu.Unlock()
			return
		}
		out = append(out, command{path: path, short: short, help: help})
		mu.Unlock()
		if depth >= maxDepth {
			return
		}
		for _, sub := range subcommands(help) {
			if sub[0] == "help" || sub[0] == "completion" {
				continue
			}
			p := append(append([]string{}, path...), sub[0])
			key := strings.Join(p, " ")
			mu.Lock()
			dup := seen[key]
			seen[key] = true
			mu.Unlock()
			if dup {
				continue
			}
			wg.Add(1)
			go visit(p, sub[1], depth+1)
		}
	}
	wg.Add(1)
	visit(nil, "", 0)
	wg.Wait()
	// kubectl keeps its global flags on a separate "options" page
	if h := runHelp(ctx, bin, []string{"options"}); h != "" && strings.Contains(h, "--") {
		seen := false
		for _, c := range out {
			if len(c.path) == 1 && c.path[0] == "options" {
				seen = true
			}
		}
		if !seen {
			out = append(out, command{path: []string{"options"}, short: "global options", help: h})
		}
	}
	return out
}

func runHelp(ctx context.Context, bin string, path []string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(append([]string{}, path...), "--help")...)
	cmd.Env = append(os.Environ(), "KUBECONFIG="+os.DevNull)
	b, _ := cmd.CombinedOutput()
	s := string(b)
	if strings.Contains(s, "unknown command") || strings.Contains(s, "unknown flag") {
		return ""
	}
	return s
}

func subcommands(help string) [][2]string {
	var out [][2]string
	in := false
	for _, line := range strings.Split(help, "\n") {
		if sectionRe.MatchString(strings.TrimSpace(line)) && !strings.HasPrefix(line, "  ") {
			in = true
			continue
		}
		if !in {
			continue
		}
		if strings.TrimSpace(line) == "" {
			in = false
			continue
		}
		if m := cmdLineRe.FindStringSubmatch(line); m != nil {
			out = append(out, [2]string{m[1], strings.TrimSpace(m[2])})
		}
	}
	return out
}

var (
	shortcodeRe = regexp.MustCompile(`\{\{[<%][^}]*[%>]\}\}`)
	titleRe     = regexp.MustCompile(`(?m)^title:\s*(.+)$`)
)

func buildDocs(ctx context.Context, dir string, s Spec) ([]string, error) {
	var ids []string
	var firstErr error
	for i, page := range s.Docs.Pages {
		s.progress("reading the docs %d/%d", i+1, len(s.Docs.Pages))
		text, ref, err := fetchPage(s.Docs, page)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ui.Detail("docs %s/%s/%s", s.Docs.RawBase, ref, page)
		pageTitle, body := splitFrontmatter(text)
		pageSlug := Slug(strings.TrimSuffix(filepath.Base(page), ".md"))
		source := fmt.Sprintf("%s/%s/%s", s.Docs.RawBase, ref, page)
		for n, sec := range sections(body) {
			if len(strings.Fields(sec.body)) < 20 {
				continue
			}
			if strings.TrimSpace(sec.title) == "" {
				sec.title = fmt.Sprintf("part %d", n+1)
			}
			id := fmt.Sprintf("kube.%s.doc.%s.%s", s.Tool, pageSlug, Slug(sec.title))
			title := pageTitle + ": " + sec.title
			err := write(dir, Concept{
				ID: id, Type: "Doc", Title: title, Description: summary(sec.body),
				Tool: s.Tool, Version: s.Version, Sources: []string{source},
				Body: "# " + title + "\n\n" + sec.body,
				Path: filepath.Join("docs", pageSlug+"."+Slug(sec.title)+".md"),
			})
			if err != nil {
				return ids, err
			}
			ids = append(ids, id)
		}
	}
	return ids, firstErr
}

func fetchPage(d *DocSource, page string) (string, string, error) {
	var lastErr error
	for _, ref := range d.Refs {
		text, code, err := fetch.Text(fmt.Sprintf("%s/%s/%s", d.RawBase, ref, page))
		if err == nil {
			return text, ref, nil
		}
		lastErr = err
		if code != 404 {
			break
		}
	}
	return "", "", lastErr
}

func splitFrontmatter(text string) (string, string) {
	title := ""
	if strings.HasPrefix(text, "---") {
		if end := strings.Index(text[3:], "\n---"); end >= 0 {
			fm := text[3 : 3+end]
			if m := titleRe.FindStringSubmatch(fm); m != nil {
				title = strings.Trim(strings.TrimSpace(m[1]), `"'`)
			}
			text = text[3+end+4:]
		}
	}
	text = shortcodeRe.ReplaceAllString(text, "")
	return title, text
}

type section struct{ title, body string }

func sections(body string) []section {
	var out []section
	cur := section{title: "Overview"}
	var b strings.Builder
	flush := func() {
		cur.body = strings.TrimSpace(b.String())
		out = append(out, cur)
		b.Reset()
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			cur = section{title: strings.TrimSpace(strings.TrimPrefix(line, "## "))}
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	flush()
	// a title like "Before you begin {#before-you-begin}" keeps only its words
	for i := range out {
		if j := strings.Index(out[i].title, "{#"); j > 0 {
			out[i].title = strings.TrimSpace(out[i].title[:j])
		}
	}
	return out
}

func summary(body string) string {
	for _, line := range strings.Split(body, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "```") || strings.HasPrefix(l, "<") || strings.HasPrefix(l, "-") {
			continue
		}
		if len(l) > 200 {
			l = l[:200] + "…"
		}
		return l
	}
	return ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Subcommands lists the subcommands a cobra-style --help page names.
func Subcommands(help string) []string {
	var out []string
	for _, s := range subcommands(help) {
		out = append(out, s[0])
	}
	return out
}

var flagLineRe = regexp.MustCompile(`^\s+(?:-([A-Za-z0-9]), )?--([A-Za-z0-9][\w-]*)`)
var shortOnlyRe = regexp.MustCompile(`^\s+-([A-Za-z0-9])[,=\s]`)

// Flags returns the long and short flags a --help page documents.
func Flags(help string) (long, short map[string]bool) {
	long, short = map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(help, "\n") {
		if m := flagLineRe.FindStringSubmatch(line); m != nil {
			long[m[2]] = true
			if m[1] != "" {
				short[m[1]] = true
			}
		} else if m := shortOnlyRe.FindStringSubmatch(line); m != nil {
			short[m[1]] = true
		}
	}
	return long, short
}

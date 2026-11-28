// Package bundle builds and loads OKF-style knowledge bundles: one folder per
// tool and version, one Markdown concept per file, YAML frontmatter with a flat
// concept id, a type, and the sources it was generated from.
//
//	bundles/kubeadm@v1.34.2/
//	  index.md                       type: Bundle
//	  agent.md                       type: Agent
//	  reference/kubeadm-init.md      type: Reference  (from `kubeadm init --help`)
//	  docs/create-cluster-kubeadm.initializing-your-control-plane-node.md   type: Doc
//	  evals/...                      type: Eval (never loaded into a prompt)
package bundle

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

type Concept struct {
	ID          string
	Type        string
	Title       string
	Description string
	Tool        string
	Version     string
	Sources     []string
	Body        string
	Path        string
}

// FolderName is the bundle folder for a tool version.
func FolderName(tool, version string) string { return tool + "@" + version }

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func Slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		s = "x"
	}
	return s
}

func write(dir string, c Concept) error {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %s\n", c.ID)
	fmt.Fprintf(&b, "type: %s\n", c.Type)
	fmt.Fprintf(&b, "title: %s\n", strconv.Quote(c.Title))
	fmt.Fprintf(&b, "description: %s\n", strconv.Quote(c.Description))
	fmt.Fprintf(&b, "tool: %s\n", c.Tool)
	fmt.Fprintf(&b, "version: %s\n", c.Version)
	b.WriteString("generated:\n  by: kube\n")
	fmt.Fprintf(&b, "  at: %s\n", time.Now().UTC().Format("2006-01-02"))
	if len(c.Sources) > 0 {
		b.WriteString("sources:\n")
		for _, s := range c.Sources {
			fmt.Fprintf(&b, "  - %s\n", strconv.Quote(s))
		}
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(c.Body))
	b.WriteString("\n")
	p := filepath.Join(dir, c.Path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(b.String()), 0o644)
}

// LoadAll reads every concept of the given bundle folders. Eval concepts are
// skipped: a model that can read the answer key makes the evals meaningless.
func LoadAll(folders []string) ([]Concept, error) {
	var out []Concept
	for _, f := range folders {
		root := filepath.Join(paths.Bundles(), f)
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
				return nil
			}
			c, err := parse(p)
			if err != nil || c.Type == "Eval" || c.Type == "Bundle" {
				return nil
			}
			out = append(out, c)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func parse(p string) (Concept, error) {
	f, err := os.Open(p)
	if err != nil {
		return Concept{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	c := Concept{Path: p}
	state := 0 // 0 before, 1 in frontmatter, 2 body
	var body strings.Builder
	for sc.Scan() {
		line := sc.Text()
		switch state {
		case 0:
			if line == "---" {
				state = 1
			}
		case 1:
			if line == "---" {
				state = 2
				continue
			}
			if strings.HasPrefix(line, " ") {
				continue
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			if u, err := strconv.Unquote(v); err == nil {
				v = u
			}
			switch k {
			case "id":
				c.ID = v
			case "type":
				c.Type = v
			case "title":
				c.Title = v
			case "description":
				c.Description = v
			case "tool":
				c.Tool = v
			case "version":
				c.Version = v
			}
		default:
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	c.Body = body.String()
	if c.ID == "" {
		return c, fmt.Errorf("%s: no id", p)
	}
	return c, sc.Err()
}

// Installed lists bundle folders on disk.
func Installed() []string {
	entries, _ := os.ReadDir(paths.Bundles())
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

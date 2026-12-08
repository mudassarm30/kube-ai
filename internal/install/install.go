package install

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/audit"
	"github.com/mudassarm30/kube-ai/internal/bundle"
	"github.com/mudassarm30/kube-ai/internal/fetch"
	"github.com/mudassarm30/kube-ai/internal/learn"
	"github.com/mudassarm30/kube-ai/internal/localmodel"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/okfindex"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/skills"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// ParseSpec splits "kubeadm@v1.34.2" into name and version.
func ParseSpec(spec string) (string, string) {
	name, ver, _ := strings.Cut(strings.ToLower(strings.TrimSpace(spec)), "@")
	if ver != "" && !strings.HasPrefix(ver, "v") {
		ver = "v" + ver
	}
	return name, ver
}

type step struct {
	recipe  *Recipe
	version string
}

// Install installs a tool (and what it requires, at the same version) and learns it.
func Install(spec string, withDocs bool) error { return InstallFor(spec, "", withDocs) }

// InstallFor is Install with the reason shown in the question, e.g. "This needs helm".
func InstallFor(spec, reason string, withDocs bool) error {
	name, version := ParseSpec(spec)
	r, ok := Recipes[name]
	if !ok {
		return fmt.Errorf("no install recipe for %q (known: %s)", name, strings.Join(Names(), ", "))
	}
	if !r.Supported(runtime.GOOS) {
		return fmt.Errorf("%s runs only on %s nodes; on %s use `kube install kind` for a local cluster, or run kube on the Linux node", name, strings.Join(r.OSes, "/"), runtime.GOOS)
	}
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	if _, ok := lf.Tools[name]; !ok && version == "" {
		// Already on PATH (installed by a package manager, say): use it rather than download a second copy.
		if p, err := exec.LookPath(name); err == nil {
			if v := Detect(r, p); v != "" {
				lf.Tools[name] = lock.Tool{Name: name, Version: v, Path: p, Source: "adopted", InstalledAt: time.Now().UTC()}
				if err := lf.Save(); err != nil {
					return err
				}
				ui.Info("%s %s %s is already installed at %s; kube will use it.", ui.Green("●"), name, v, p)
				return EnsureBundle(name, withDocs)
			}
		}
	}
	if version == "" && r.SameVersion {
		// Keep Kubernetes components on one version: follow an installed sibling.
		for _, dep := range r.Requires {
			if t, ok := lf.Tools[dep]; ok && t.Source == "installed" {
				version = t.Version
				break
			}
		}
	}
	if version == "" {
		t := ui.Start("Checking the latest " + name)
		version, err = r.Latest()
		t.Done("")
		if err != nil {
			return fmt.Errorf("resolve latest %s version: %w", name, err)
		}
	}

	plan := []step{{r, version}}
	for _, dep := range r.Requires {
		dr := Recipes[dep]
		if t, ok := lf.Tools[dep]; ok && t.Version == version {
			continue
		}
		if dr.Supported(runtime.GOOS) {
			plan = append(plan, step{dr, version})
		}
	}

	var what []string
	for _, s := range plan {
		what = append(what, s.recipe.Name+" "+s.version)
		a := s.recipe.Artifact(s.version, runtime.GOOS, runtime.GOARCH)
		ui.Detail("%s from %s", s.recipe.Name, a.URL)
	}
	ui.Detail("into %s; bundles from --help%s", paths.Bin(), map[bool]string{true: " and the docs at the matching git ref"}[withDocs])
	q := "Install " + joinAnd(what) + "?"
	if reason != "" {
		q = reason + ". " + q
	}
	if len(r.NodeNotes) > 0 {
		ui.Info("%s", ui.Dim("  This node also needs a container runtime, swap off and kernel networking set up; ask kube to do it."))
		for _, n := range r.NodeNotes {
			ui.Detail("needs: %s", n)
		}
	}
	if !ui.ConfirmYes(q) {
		return errors.New("cancelled")
	}
	for _, s := range plan {
		if err := installOne(lf, s.recipe, s.version, withDocs); err != nil {
			return err
		}
	}
	return nil
}

func joinAnd(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

func installOne(lf *lock.File, r *Recipe, version string, withDocs bool) error {
	if err := paths.Ensure(); err != nil {
		return err
	}
	a := r.Artifact(version, runtime.GOOS, runtime.GOARCH)
	tmp, err := os.MkdirTemp("", "kube-dl-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	task := ui.Start("Installing " + r.Name + " " + version)
	fail := func(err error) error { task.Fail(err); return err }
	task.Status("downloading")
	ui.Detail("GET %s", a.URL)
	dl := filepath.Join(tmp, "download")
	got, err := fetch.File(a.URL, dl)
	if err != nil {
		return fail(err)
	}
	task.Status("verifying")
	want, err := fetch.Checksum(a.SHAURL, a.FileName)
	if err != nil {
		return fail(fmt.Errorf("checksum for %s: %w", r.Name, err))
	}
	if got != want {
		return fail(fmt.Errorf("checksum mismatch for %s: got %s, published %s", r.Name, got, want))
	}
	ui.Detail("sha256 %s verified against %s", got, a.SHAURL)

	bin := dl
	switch a.Archive {
	case "tar.gz":
		bin, err = extractTarGz(dl, a.Member, tmp)
	case "zip":
		bin, err = extractZip(dl, a.Member, tmp)
	}
	if err != nil {
		return fail(err)
	}
	dst := filepath.Join(paths.Bin(), paths.Exe(r.Name))
	if err := copyFile(bin, dst); err != nil {
		return fail(err)
	}
	if err := os.Chmod(dst, 0o755); err != nil {
		return fail(err)
	}
	ui.Detail("installed %s", dst)

	t := lock.Tool{Name: r.Name, Version: version, Path: dst, SHA256: got, Source: "installed", InstalledAt: time.Now().UTC()}
	concepts := 0
	if b, n, err := buildBundle(r, t, withDocs, task); err == nil {
		t.Bundle, concepts = b, n
	} else {
		ui.Warn("%s is installed, but kube could not learn it: %v", r.Name, err)
	}
	lf.Tools[r.Name] = t
	if err := lf.Save(); err != nil {
		return fail(err)
	}
	audit.Write(audit.Entry{Kind: "install", Command: r.Name + "@" + version, Note: got})
	task.Done("%s %s ready %s", ui.Bold(r.Name), version, ui.Dim(fmt.Sprintf("· learned %d concepts", concepts)))
	return nil
}

// buildBundle learns a tool: its --help tree and docs, skills when the brain writes
// them at install time, and the search index. It reports progress on task.
func buildBundle(r *Recipe, t lock.Tool, withDocs bool, task *ui.Task) (string, int, error) {
	var docs *bundle.DocSource
	if withDocs && len(r.Docs.Pages) > 0 {
		docs = &bundle.DocSource{RawBase: r.Docs.RawBase, Refs: r.Docs.Refs(t.Version), Pages: r.Docs.Pages}
	}
	task.Status("reading its --help")
	name, err := bundle.Build(context.Background(), bundle.Spec{
		Tool: r.Name, Version: t.Version, Binary: t.Path, Description: r.Description, Docs: docs,
		Progress: func(s string) { task.Status("%s", s) },
	})
	if err != nil {
		return "", 0, err
	}
	ui.Detail("bundle %s", filepath.Join(paths.Bundles(), name))
	t.Bundle = name
	skills.Add(t)
	if learn.AtInstall() {
		task.Status("writing skills")
		if _, err := learn.Distill(name, task); err != nil {
			ui.Detail("skills not written: %v (the bundle works without them)", err)
		}
	} else if learn.Model() != nil {
		ui.Detail("skills: run `kube bundle learn %s` to have the brain write them (minutes on a laptop CPU)", r.Name)
	}
	task.Status("indexing")
	ix, err := IndexBundle(name)
	if err != nil {
		ui.Warn("search index for %s not built: %v", name, err)
		return name, 0, nil
	}
	return name, len(ix.Docs), nil
}

// IndexBundle (re)builds a bundle's okf.index, with semantic vectors when the
// brain's embedding model is installed.
func IndexBundle(folder string) (*okfindex.Index, error) {
	var embed okfindex.Embedder
	embedModel := ""
	if m, ok := localmodel.Find("embed"); ok && localmodel.Installed(m) && localmodel.ServerBinary() != "" {
		embed, embedModel = localmodel.Embed, m.File
	}
	ix, err := okfindex.Build(context.Background(), folder, embed, embedModel)
	if err != nil && embed != nil {
		ui.Detail("%v; indexing without them", err)
		ix, err = okfindex.Build(context.Background(), folder, nil, "")
	}
	if err == nil {
		vec := ""
		if ix.EmbedModel != "" {
			vec = ", with semantic vectors"
		}
		ui.Detail("indexed %d concepts%s", len(ix.Docs), vec)
	}
	return ix, err
}

// EnsureBundle builds the bundle of a tool that is in tools.lock but has none yet
// (a tool adopted from PATH, or one whose bundle was deleted).
func EnsureBundle(name string, withDocs bool) error { return learnTool(name, withDocs, false) }

// Relearn rebuilds a tool's bundle from the binary on disk (after an upgrade, say).
func Relearn(name string, withDocs bool) error { return learnTool(name, withDocs, true) }

func learnTool(name string, withDocs, force bool) error {
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	t, ok := lf.Tools[name]
	if !ok {
		return fmt.Errorf("%s is not installed", name)
	}
	if t.Bundle != "" && !force {
		if _, err := os.Stat(filepath.Join(paths.Bundles(), t.Bundle)); err == nil {
			return nil
		}
	}
	r := recipeFor(t)
	if v := Detect(r, t.Path); v != "" {
		t.Version = v
	}
	task := ui.Start("Learning " + t.Name + " " + t.Version)
	b, n, err := buildBundle(r, t, withDocs, task)
	if err != nil {
		task.Fail(err)
		return err
	}
	task.Done("Learned %s %s %s", ui.Bold(t.Name), t.Version, ui.Dim(fmt.Sprintf("· %d concepts", n)))
	t.Bundle = b
	lf.Tools[name] = t
	return lf.Save()
}

// recipeFor returns the recipe of a known tool, or a minimal one for a tool the agent installed.
func recipeFor(t lock.Tool) *Recipe {
	if r, ok := Recipes[t.Name]; ok {
		return r
	}
	return &Recipe{Name: t.Name, Description: firstNonEmpty(t.Description, t.Name), VersionArgs: []string{"version"}}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var versionRe = regexp.MustCompile(`v\d+\.\d+\.\d+`)

// Detect returns the version of an installed binary, or "".
func Detect(r *Recipe, binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, binPath, r.VersionArgs...).CombinedOutput()
	return versionRe.FindString(string(out))
}

// Adopt records tools already on PATH (installed by someone else). It builds no
// bundle: kube starts with no knowledge and learns a tool the first time a prompt needs it.
func Adopt() []string {
	lf, err := lock.Load()
	if err != nil {
		return nil
	}
	var found []string
	for _, n := range Names() {
		if _, ok := lf.Tools[n]; ok {
			continue
		}
		p, err := exec.LookPath(n)
		if err != nil {
			continue
		}
		r := Recipes[n]
		v := Detect(r, p)
		if v == "" {
			continue
		}
		lf.Tools[n] = lock.Tool{Name: n, Version: v, Path: p, Source: "adopted", InstalledAt: time.Now().UTC()}
		found = append(found, n+"@"+v)
	}
	_ = lf.Save()
	return found
}

// Drift reports tools whose binary no longer matches the version in tools.lock.
func Drift() []string {
	lf, err := lock.Load()
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range lf.Sorted() {
		if v := Detect(recipeFor(t), t.Path); v != "" && v != t.Version {
			out = append(out, fmt.Sprintf("%s: lock says %s, binary is %s (run `kube install %s@%s` or `kube bundle build %s`)", t.Name, t.Version, v, t.Name, v, t.Name))
		}
	}
	return out
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Remove(dst) // Windows cannot rename over an existing file
	return os.Rename(tmp, dst)
}

func extractTarGz(archive, member, dir string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return "", fmt.Errorf("%s not found in archive", member)
		}
		if err != nil {
			return "", err
		}
		if h.Name == member {
			out := filepath.Join(dir, "extracted")
			w, err := os.Create(out)
			if err != nil {
				return "", err
			}
			_, err = io.Copy(w, io.LimitReader(tr, 1<<30))
			w.Close()
			return out, err
		}
	}
}

func extractZip(archive, member, dir string) (string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != member {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		defer rc.Close()
		out := filepath.Join(dir, "extracted")
		w, err := os.Create(out)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(w, io.LimitReader(rc, 1<<30))
		w.Close()
		return out, err
	}
	return "", fmt.Errorf("%s not found in archive", member)
}

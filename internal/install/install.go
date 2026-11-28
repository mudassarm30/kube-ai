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

	"github.com/kube-ai/kube/internal/audit"
	"github.com/kube-ai/kube/internal/bundle"
	"github.com/kube-ai/kube/internal/fetch"
	"github.com/kube-ai/kube/internal/learn"
	"github.com/kube-ai/kube/internal/localmodel"
	"github.com/kube-ai/kube/internal/lock"
	"github.com/kube-ai/kube/internal/okfindex"
	"github.com/kube-ai/kube/internal/paths"
	"github.com/kube-ai/kube/internal/ui"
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

// Install installs a tool (and what it requires) plus the matching knowledge bundle.
func Install(spec string, withDocs bool) error {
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
		if version, err = r.Latest(); err != nil {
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

	ui.Info("%s", ui.Dim("Plan"))
	for _, s := range plan {
		a := s.recipe.Artifact(s.version, runtime.GOOS, runtime.GOARCH)
		ui.Info("  %s %s %s  %s", ui.Amber("[install]"), ui.Bold(s.recipe.Name+" "+s.version), ui.Dim("("+runtime.GOOS+"/"+runtime.GOARCH+")"), ui.Dim(a.URL))
	}
	ui.Info("  build knowledge bundles for the same versions (--help tree%s)", map[bool]string{true: " + docs at the matching git ref"}[withDocs])
	ui.Info("  into %s", paths.Bin())
	if len(r.NodeNotes) > 0 {
		ui.Info("\nThis node also needs (not changed by this step; ask kube to set them up):")
		for _, n := range r.NodeNotes {
			ui.Info("  - %s", n)
		}
	}
	if !ui.Confirm("\nProceed?") {
		return errors.New("cancelled")
	}
	for _, s := range plan {
		if err := installOne(lf, s.recipe, s.version, withDocs); err != nil {
			return err
		}
	}
	return nil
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

	ui.Step("downloading %s %s", r.Name, version)
	dl := filepath.Join(tmp, "download")
	got, err := fetch.File(a.URL, dl)
	if err != nil {
		return err
	}
	want, err := fetch.Checksum(a.SHAURL, a.FileName)
	if err != nil {
		return fmt.Errorf("checksum for %s: %w", r.Name, err)
	}
	if got != want {
		return fmt.Errorf("checksum mismatch for %s: got %s, published %s", r.Name, got, want)
	}
	ui.Note("  sha256 verified %s…", got[:16])

	bin := dl
	switch a.Archive {
	case "tar.gz":
		bin, err = extractTarGz(dl, a.Member, tmp)
	case "zip":
		bin, err = extractZip(dl, a.Member, tmp)
	}
	if err != nil {
		return err
	}
	dst := filepath.Join(paths.Bin(), paths.Exe(r.Name))
	if err := copyFile(bin, dst); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0o755); err != nil {
		return err
	}

	t := lock.Tool{Name: r.Name, Version: version, Path: dst, SHA256: got, Source: "installed", InstalledAt: time.Now().UTC()}
	if b, err := buildBundle(r, t, withDocs); err == nil {
		t.Bundle = b
	} else {
		ui.Warn("bundle for %s not built: %v", r.Name, err)
	}
	lf.Tools[r.Name] = t
	if err := lf.Save(); err != nil {
		return err
	}
	audit.Write(audit.Entry{Kind: "install", Command: r.Name + "@" + version, Note: got})
	ui.Success("%s %s installed and learned %s", ui.Bold(r.Name), version, ui.Dim("("+t.Bundle+")"))
	return nil
}

func buildBundle(r *Recipe, t lock.Tool, withDocs bool) (string, error) {
	var docs *bundle.DocSource
	if withDocs && len(r.Docs.Pages) > 0 {
		docs = &bundle.DocSource{RawBase: r.Docs.RawBase, Refs: r.Docs.Refs(t.Version), Pages: r.Docs.Pages}
	}
	name, err := bundle.Build(context.Background(), bundle.Spec{
		Tool: r.Name, Version: t.Version, Binary: t.Path, Description: r.Description, Docs: docs,
	})
	if err != nil {
		return "", err
	}
	if learn.AtInstall() {
		if _, err := learn.Distill(name); err != nil {
			ui.Warn("skills for %s not learned: %v (the raw bundle is still usable)", name, err)
		}
	} else if learn.Model() != nil {
		ui.Info("  (to add task skills written by the brain: kube bundle learn %s — takes a few minutes on a laptop CPU)", r.Name)
	}
	if _, err := IndexBundle(name); err != nil {
		ui.Warn("index for %s not built: %v", name, err)
	}
	return name, nil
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
		ui.Warn("%v; indexing without them", err)
		ix, err = okfindex.Build(context.Background(), folder, nil, "")
	}
	if err == nil {
		vec := ""
		if ix.EmbedModel != "" {
			vec = ", with semantic vectors"
		}
		ui.Note("  indexed %d concepts%s", len(ix.Docs), vec)
	}
	return ix, err
}

// EnsureBundle builds the bundle of a tool that is in tools.lock but has none yet
// (a tool adopted from PATH, or one whose bundle was deleted).
func EnsureBundle(name string, withDocs bool) error {
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	t, ok := lf.Tools[name]
	if !ok {
		return fmt.Errorf("%s is not installed", name)
	}
	if t.Bundle != "" {
		if _, err := os.Stat(filepath.Join(paths.Bundles(), t.Bundle)); err == nil {
			return nil
		}
	}
	r := recipeFor(t)
	if v := Detect(r, t.Path); v != "" {
		t.Version = v
	}
	ui.Step("learning %s %s (building its bundle)", t.Name, t.Version)
	b, err := buildBundle(r, t, withDocs)
	if err != nil {
		return err
	}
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

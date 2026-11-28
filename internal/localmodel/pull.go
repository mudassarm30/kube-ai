package localmodel

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kube-ai/kube/internal/paths"
)

// platform is the runtime folder name: a brain may carry several (the macOS app ships both CPUs).
func platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

func runtimeDir() string { return filepath.Join(paths.Models(), "runtime", platform()) }

// BrainDirs are the places kube looks for its brain (runtime + models), in order:
// the folder the installer ships next to the kube executable, then the user's own
// downloads in ~/.kube-ai/models. A brain folder holds runtime/ and *.gguf files.
func BrainDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		d := filepath.Dir(exe)
		dirs = append(dirs,
			filepath.Join(d, "brain"),                            // Windows, tarball, portable
			filepath.Join(d, "..", "Resources", "brain"),         // macOS: Kube Shell.app/Contents/Resources
			filepath.Join(d, "..", "lib", "kube-shell", "brain"), // Linux packages: /usr/lib/kube-shell/brain
		)
	}
	return append(dirs, paths.Models())
}

// ServerBinary returns the path of llama-server, or "" if no runtime is installed.
func ServerBinary() string {
	for _, d := range BrainDirs() {
		var found string
		_ = filepath.WalkDir(filepath.Join(d, "runtime", platform()), func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && (e.Name() == "llama-server" || e.Name() == "llama-server.exe") {
				found = p
				return filepath.SkipAll
			}
			return nil
		})
		if found != "" {
			return found
		}
	}
	return ""
}

// ModelPath returns where a model file is: a shipped brain first, else ~/.kube-ai/models.
func ModelPath(m Model) string {
	for _, d := range BrainDirs() {
		p := filepath.Join(d, m.File)
		if st, err := os.Stat(p); err == nil && st.Size() == m.Size {
			return p
		}
	}
	return filepath.Join(paths.Models(), m.File)
}

// Installed reports whether a tier's model file is present.
func Installed(m Model) bool {
	st, err := os.Stat(ModelPath(m))
	return err == nil && st.Size() == m.Size
}

// HasBrain reports whether a chat model and the runtime are available.
func HasBrain() (string, bool) {
	if ServerBinary() == "" {
		return "", false
	}
	for _, m := range Models {
		if m.Tier != "embed" && Installed(m) {
			return m.Tier, true
		}
	}
	return "", false
}

// Pull downloads the runtime (once) and the model of a tier, verifying both.
func Pull(tier string, progress io.Writer) error {
	m, ok := Find(tier)
	if !ok {
		return fmt.Errorf("unknown model tier %q", tier)
	}
	if err := paths.Ensure(); err != nil {
		return err
	}
	if ServerBinary() == "" {
		a, ok := runtimes[runtime.GOOS+"/"+runtime.GOARCH]
		_ = os.RemoveAll(runtimeDir())
		if !ok {
			return fmt.Errorf("no llama.cpp runtime for %s/%s", runtime.GOOS, runtime.GOARCH)
		}
		fmt.Fprintf(progress, "→ downloading the brain's runtime (llama.cpp %s, %s)\n", RuntimeTag, a.File)
		tmp := filepath.Join(paths.Models(), a.File+".part")
		if err := download(runtimeURL(a), tmp, a.SHA256, 0, progress); err != nil {
			return err
		}
		if err := extract(tmp, runtimeDir()); err != nil {
			return err
		}
		os.Remove(tmp)
		if ServerBinary() == "" {
			return fmt.Errorf("llama-server not found in %s", a.File)
		}
	}
	if Installed(m) {
		fmt.Fprintf(progress, "✓ %s model already present (%s)\n", m.Tier, m.File)
		return nil
	}
	fmt.Fprintf(progress, "→ downloading the %s model %s (%s)\n", m.Tier, m.File, human(m.Size))
	dst := filepath.Join(paths.Models(), m.File)
	part := dst + ".part"
	if err := download(m.URL(), part, m.SHA256, m.Size, progress); err != nil {
		return err
	}
	return os.Rename(part, dst)
}

// download fetches url into dst, resuming a partial file, and checks the sha256.
func download(url, dst, wantSHA string, size int64, progress io.Writer) error {
	var have int64
	if st, err := os.Stat(dst); err == nil {
		have = st.Size()
	}
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := (&http.Client{Timeout: 2 * time.Hour}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		flags |= os.O_TRUNC
		have = 0
	case http.StatusRequestedRangeNotSatisfiable:
		// already complete
	default:
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		f, err := os.OpenFile(dst, flags, 0o644)
		if err != nil {
			return err
		}
		total := size
		if total == 0 && resp.ContentLength > 0 {
			total = have + resp.ContentLength
		}
		_, err = io.Copy(f, &meter{r: resp.Body, n: have, total: total, w: progress})
		f.Close()
		fmt.Fprintln(progress)
		if err != nil {
			return fmt.Errorf("download interrupted (run the same command again to resume): %w", err)
		}
	}
	got, err := fileSHA(dst)
	if err != nil {
		return err
	}
	if got != wantSHA {
		os.Remove(dst)
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(dst), got, wantSHA)
	}
	fmt.Fprintf(progress, "  sha256 verified %s…\n", got[:16])
	return nil
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type meter struct {
	r        io.Reader
	n, total int64
	w        io.Writer
	last     time.Time
}

func (m *meter) Read(p []byte) (int, error) {
	k, err := m.r.Read(p)
	m.n += int64(k)
	if time.Since(m.last) > 500*time.Millisecond || err == io.EOF {
		m.last = time.Now()
		if m.total > 0 {
			fmt.Fprintf(m.w, "\r  %s / %s (%d%%)   ", human(m.n), human(m.total), m.n*100/m.total)
		} else {
			fmt.Fprintf(m.w, "\r  %s   ", human(m.n))
		}
	}
	return k, err
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", n>>10)
	}
}

// extract unpacks a .tar.gz or .zip into dir, refusing paths that escape it.
func extract(archive, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	safe := func(name string) (string, error) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if !strings.HasPrefix(p, filepath.Clean(dir)+string(os.PathSeparator)) {
			return "", fmt.Errorf("unsafe path %q in archive", name)
		}
		return p, nil
	}
	if strings.HasSuffix(archive, ".zip.part") || strings.HasSuffix(archive, ".zip") {
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			p, err := safe(f.Name)
			if err != nil {
				return err
			}
			if f.FileInfo().IsDir() {
				os.MkdirAll(p, 0o755)
				continue
			}
			os.MkdirAll(filepath.Dir(p), 0o755)
			rc, err := f.Open()
			if err != nil {
				return err
			}
			w, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode()|0o644)
			if err == nil {
				_, err = io.Copy(w, rc)
				w.Close()
			}
			rc.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		p, err := safe(h.Name)
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(p, 0o755)
		case tar.TypeSymlink:
			if strings.Contains(h.Linkname, "..") || filepath.IsAbs(h.Linkname) {
				return fmt.Errorf("unsafe link %q in archive", h.Name)
			}
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.Remove(p)
			if err := os.Symlink(h.Linkname, p); err != nil {
				return err
			}
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(p), 0o755)
			w, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode)|0o644)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, tr)
			w.Close()
			if err != nil {
				return err
			}
		}
	}
}

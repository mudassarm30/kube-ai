// Package selfdocs is kube's knowledge about itself: an OKF bundle (kube@self) with
// its own commands, trusted hosts, verbose output, the brain, learning and data.
// It is written on first use and always searched, so questions about kube are
// answered from kube's documentation, not guessed from kubectl's.
package selfdocs

import (
	"embed"
	"os"
	"path/filepath"

	"github.com/mudassarm30/kube-ai/internal/paths"
)

//go:embed docs/*.md
var docs embed.FS

// Folder is the self bundle's folder; Version stamps it so an upgraded kube rewrites it.
const Folder = "kube@self"

// Ensure writes the self bundle for this kube version; it reports whether it changed.
func Ensure(version string) (bool, error) {
	dir := filepath.Join(paths.Bundles(), Folder)
	stamp := filepath.Join(dir, ".version")
	if b, err := os.ReadFile(stamp); err == nil && string(b) == version {
		return false, nil
	}
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	entries, err := docs.ReadDir("docs")
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		b, err := docs.ReadFile("docs/" + e.Name())
		if err != nil {
			return false, err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			return false, err
		}
	}
	return true, os.WriteFile(stamp, []byte(version), 0o644)
}

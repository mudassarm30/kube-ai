// Package paths resolves every location kube uses on disk, the same way on every OS.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// Home is the kube data folder: $KUBE_AI_HOME, or ~/.kube-ai.
func Home() string {
	if h := os.Getenv("KUBE_AI_HOME"); h != "" {
		return h
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, ".kube-ai")
}

func Bin() string        { return filepath.Join(Home(), "bin") }
func Bundles() string    { return filepath.Join(Home(), "bundles") }
func Models() string     { return filepath.Join(Home(), "models") }
func LockFile() string   { return filepath.Join(Home(), "tools.lock") }
func AuditLog() string   { return filepath.Join(Home(), "audit.log") }
func ConfigFile() string { return filepath.Join(Home(), "config.json") }
func Secrets() string    { return filepath.Join(Home(), "credentials") }

// Exe adds the platform's executable suffix.
func Exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Ensure creates the folder layout.
func Ensure() error {
	for _, d := range []string{Home(), Bin(), Bundles(), Models()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// PathWithBin returns PATH with kube's bin folder first, so installed tools win.
func PathWithBin() string {
	return Bin() + string(os.PathListSeparator) + os.Getenv("PATH")
}

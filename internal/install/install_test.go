package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mudassarm30/kube-ai/internal/lock"
)

func TestTrustedHosts(t *testing.T) {
	for _, ok := range []string{"https://github.com/a/b/releases/download/v1/x", "https://dl.k8s.io/release/v1/bin/linux/amd64/kubectl"} {
		if err := trusted(ok); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://github.com/x", "https://github.com.evil.io/x", "https://example.com/x", "file:///etc/passwd"} {
		if trusted(bad) == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestEveryRecipeHasAnArtifactForEachOS(t *testing.T) {
	for _, n := range Names() {
		r := Recipes[n]
		for _, goos := range []string{"linux", "darwin", "windows"} {
			if !r.Supported(goos) {
				continue
			}
			a := r.Artifact("v1.0.0", goos, "amd64")
			if a.URL == "" || a.SHAURL == "" {
				t.Errorf("%s on %s: missing URL or checksum", n, goos)
			}
		}
	}
}

func TestMinikubeArtifact(t *testing.T) {
	a := Recipes["minikube"].Artifact("v1.37.0", "linux", "amd64")
	if a.URL != "https://github.com/kubernetes/minikube/releases/download/v1.37.0/minikube-linux-amd64" || a.SHAURL != a.URL+".sha256" {
		t.Errorf("linux: %+v", a)
	}
	if w := Recipes["minikube"].Artifact("v1.37.0", "windows", "amd64"); !strings.HasSuffix(w.URL, "minikube-windows-amd64.exe") {
		t.Errorf("windows: %+v", w)
	}
}

// A tool already on PATH is adopted, not downloaded again.
func TestInstallAdoptsToolOnPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("KUBE_AI_HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo v1.37.0; else echo 'Usage: minikube [command]'; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "minikube"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := InstallFor("minikube", "", false); err != nil {
		t.Fatal(err)
	}
	lf, err := lock.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := lf.Tools["minikube"]
	if m.Source != "adopted" || m.Version != "v1.37.0" || m.Path != filepath.Join(bin, "minikube") {
		t.Errorf("lock entry: %+v", m)
	}
}

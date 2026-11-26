package install

import "testing"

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

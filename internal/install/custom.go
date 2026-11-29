package install

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/mudassarm30/kube-ai/internal/audit"
	"github.com/mudassarm30/kube-ai/internal/config"
	"github.com/mudassarm30/kube-ai/internal/lock"
	"github.com/mudassarm30/kube-ai/internal/paths"
	"github.com/mudassarm30/kube-ai/internal/ui"
)

// TrustedHosts are the only hosts a model-proposed download may come from.
var TrustedHosts = []string{"github.com", "dl.k8s.io", "get.helm.sh", "storage.googleapis.com", "releases.hashicorp.com"}

// Proposal is an install source the agent proposes for a tool kube has no recipe for.
type Proposal struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	URL         string `json:"url"`
	ChecksumURL string `json:"checksumUrl"`
	Archive     string `json:"archive"` // "", "tar.gz", "zip"
	Member      string `json:"member"`  // binary path inside the archive
	FileName    string `json:"fileName"`
}

// UntrustedError: a download from a host that is not trusted.
type UntrustedError struct{ Host string }

func (e *UntrustedError) Error() string {
	return e.Host + " is not a trusted download host (trusted: " + strings.Join(Trusted(), ", ") + "; add one with kube trust add <host>)"
}

// Trusted is the built-in trusted hosts plus the ones the user added with `kube trust add`.
func Trusted() []string {
	out := append([]string{}, TrustedHosts...)
	if cfg, err := config.Load(); err == nil {
		out = append(out, cfg.TrustedHosts...)
	}
	return out
}

func trusted(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("%q is not an https URL", raw)
	}
	for _, h := range Trusted() {
		if u.Hostname() == h {
			return nil
		}
	}
	return &UntrustedError{Host: u.Hostname()}
}

// InstallProposal installs a tool from a model-proposed source: https only, a
// trusted host, a published checksum that must match, and the user's confirmation.
func InstallProposal(p Proposal, withDocs bool) error {
	if p.Name == "" || p.Version == "" {
		return errors.New("proposal needs a name and a version")
	}
	if err := trusted(p.URL); err != nil {
		return err
	}
	if p.ChecksumURL == "" {
		return fmt.Errorf("refusing to install %s without a published checksum", p.Name)
	}
	if err := trusted(p.ChecksumURL); err != nil {
		return err
	}
	if p.FileName == "" {
		p.FileName = p.URL[strings.LastIndex(p.URL, "/")+1:]
	}
	ui.Info("kube has no recipe for %s. The brain found %s %s at:", ui.Bold(p.Name), p.Name, p.Version)
	ui.Info("  %s", ui.Dim(p.URL))
	ui.Detail("checksum %s", p.ChecksumURL)
	if !ui.ConfirmDestructive("This software comes from a source the brain chose.") {
		return errors.New("cancelled")
	}
	r := &Recipe{
		Name: p.Name, Description: firstNonEmpty(p.Description, p.Name), VersionArgs: []string{"version"},
		Artifact: func(string, string, string) Artifact {
			return Artifact{URL: p.URL, SHAURL: p.ChecksumURL, Archive: p.Archive, Member: p.Member, FileName: p.FileName}
		},
	}
	lf, err := lock.Load()
	if err != nil {
		return err
	}
	if err := installOne(lf, r, p.Version, withDocs); err != nil {
		return err
	}
	t := lf.Tools[p.Name]
	t.Source, t.Origin, t.Description = "agent", p.URL, p.Description
	lf.Tools[p.Name] = t
	audit.Write(audit.Entry{Kind: "install", Command: p.Name + "@" + p.Version, Note: "agent-proposed " + p.URL})
	return lf.Save()
}

var _ = time.Now
var _ = paths.Bin

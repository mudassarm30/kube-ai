package install

import (
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/kube-ai/kube/internal/audit"
	"github.com/kube-ai/kube/internal/lock"
	"github.com/kube-ai/kube/internal/paths"
	"github.com/kube-ai/kube/internal/ui"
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

func trusted(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return fmt.Errorf("%q is not an https URL", raw)
	}
	for _, h := range TrustedHosts {
		if u.Hostname() == h {
			return nil
		}
	}
	return fmt.Errorf("%s is not a trusted download host (%s)", u.Hostname(), strings.Join(TrustedHosts, ", "))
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
	ui.Info("kube has no recipe for %s; the model proposes:", p.Name)
	ui.Info("  %s %s for %s/%s", p.Name, p.Version, runtime.GOOS, runtime.GOARCH)
	ui.Info("  download  %s", p.URL)
	ui.Info("  checksum  %s", p.ChecksumURL)
	if !ui.ConfirmDestructive("Installing software from a model-chosen source.") {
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

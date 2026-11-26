package bundle

import "testing"

func TestSubcommandsParsesCobraSections(t *testing.T) {
	help := `kubeadm: easily bootstrap a secure Kubernetes cluster

Usage:
  kubeadm [command]

Available Commands:
  certs       Commands related to handling Kubernetes certificates
  init        Run this command in order to set up the Kubernetes control plane
  join        Run this on any machine you wish to join an existing cluster

Flags:
  -h, --help   help for kubeadm
`
	got := subcommands(help)
	if len(got) != 3 || got[1][0] != "init" || got[2][1] != "Run this on any machine you wish to join an existing cluster" {
		t.Fatalf("got %v", got)
	}
}

func TestSectionsSplitOnH2(t *testing.T) {
	_, body := splitFrontmatter("---\ntitle: Install\n---\nintro words\n## Before you begin {#before}\nneed {{< glossary_tooltip term_id=\"cri\" >}} runtime\n")
	s := sections(body)
	if len(s) != 2 || s[1].title != "Before you begin" || contains(s[1].body, "{{") {
		t.Fatalf("got %+v", s)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

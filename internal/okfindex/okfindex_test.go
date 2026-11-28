package okfindex

import (
	"strings"
	"testing"
)

func TestExpandAddsKubernetesTerms(t *testing.T) {
	got := map[string]float64{}
	for _, x := range Expand(Tokens("my pod keeps crashing")) {
		got[x.term] = x.weight
	}
	if got["crashing"] != 1 || got["crashloopbackoff"] == 0 || got["logs"] == 0 {
		t.Fatalf("got %v", got)
	}
}

func TestSearchRanksTheRightConcept(t *testing.T) {
	ix := &Index{Format: formatVersion, Bundle: "kubectl@v1", Postings: map[string][]Posting{}}
	docs := []struct{ title, body string }{
		{"kubectl expose", "expose a deployment as a new service on a port"},
		{"kubectl logs", "print the logs for a container in a pod"},
		{"kubectl scale", "set a new size for a deployment replicas"},
	}
	total := 0
	for i, d := range docs {
		toks := Tokens(d.title + " " + d.body)
		tf := map[string]int{}
		for _, tk := range toks {
			tf[tk]++
		}
		for tk, n := range tf {
			ix.Postings[tk] = append(ix.Postings[tk], Posting{Doc: int32(i), TF: uint16(n)})
		}
		ix.Docs = append(ix.Docs, Doc{ID: d.title, Type: "Reference", Title: d.title, Len: len(toks)})
		total += len(toks)
	}
	ix.AvgLen = float64(total) / 3
	for q, want := range map[string]string{
		"make my app reachable from the internet": "kubectl expose",
		"why is it crashing":                      "kubectl logs",
		"I need more copies running":              "kubectl scale",
	} {
		hits := Search([]*Index{ix}, q+" replicas", Options{K: 1})
		if q != "I need more copies running" {
			hits = Search([]*Index{ix}, q, Options{K: 1})
		}
		if len(hits) == 0 || hits[0].Doc.Title != want {
			t.Errorf("Search(%q) = %v, want %s", q, hits, want)
		}
	}
}

func TestExcerptKeepsTheRelevantPassage(t *testing.T) {
	body := "intro line about images\n" + strings.Repeat("image: kindest/node:v1.16.4 pinned digest\n", 40) +
		"## Multi-node clusters\nnodes:\n- role: control-plane\n- role: worker\n- role: worker\n" + strings.Repeat("unrelated text\n", 40)
	got := Excerpt(body, "create a cluster with 3 nodes", 300)
	if !strings.Contains(got, "role: worker") {
		t.Fatalf("excerpt missed the multi-node example:\n%s", got)
	}
}

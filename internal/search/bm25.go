// Package search ranks bundle concepts for a prompt with BM25. It needs no model,
// so `kube search` works right after install.
package search

import (
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/kube-ai/kube/internal/bundle"
)

var tokenRe = regexp.MustCompile(`[a-z0-9][a-z0-9\-]*`)

var stop = map[string]bool{"the": true, "a": true, "an": true, "to": true, "of": true, "and": true, "in": true,
	"on": true, "for": true, "is": true, "it": true, "this": true, "that": true, "with": true, "my": true,
	"me": true, "i": true, "how": true, "do": true, "can": true, "be": true, "please": true, "what": true}

func tokens(s string) []string {
	var out []string
	for _, t := range tokenRe.FindAllString(strings.ToLower(s), -1) {
		if !stop[t] {
			out = append(out, t)
		}
	}
	return out
}

type Hit struct {
	Concept bundle.Concept
	Score   float64
}

// Rank returns the k best concepts for query.
func Rank(concepts []bundle.Concept, query string, k int) []Hit {
	q := tokens(query)
	if len(q) == 0 || len(concepts) == 0 {
		return nil
	}
	const k1, b = 1.2, 0.75
	docs := make([]map[string]int, len(concepts))
	lens := make([]int, len(concepts))
	df := map[string]int{}
	total := 0
	for i, c := range concepts {
		// title and description weigh more than the body
		text := strings.Repeat(c.Title+" "+c.Description+" ", 3) + c.Body
		tf := map[string]int{}
		for _, t := range tokens(text) {
			tf[t]++
			lens[i]++
		}
		for t := range tf {
			df[t]++
		}
		docs[i] = tf
		total += lens[i]
	}
	avg := float64(total) / float64(len(concepts))
	n := float64(len(concepts))
	var hits []Hit
	for i, tf := range docs {
		score := 0.0
		for _, t := range q {
			f := float64(tf[t])
			if f == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(df[t])+0.5)/(float64(df[t])+0.5))
			score += idf * f * (k1 + 1) / (f + k1*(1-b+b*float64(lens[i])/avg))
		}
		if concepts[i].Type == "Skill" {
			score *= 1.5 // a distilled procedure beats the raw page it came from
		}
		if score > 0 {
			hits = append(hits, Hit{concepts[i], score})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > k {
		hits = hits[:k]
	}
	return hits
}

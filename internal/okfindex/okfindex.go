// Package okfindex is the search index over OKF bundles. Each bundle gets an
// okf.index file when it is built: concept metadata, a BM25 inverted index over
// titles, descriptions and bodies, and (when the brain's embedding model is
// installed) one vector per concept for semantic search. At prompt time kube
// loads only these small files, ranks, and reads just the few concept bodies it
// will put in front of the model.
package okfindex

import (
	"compress/gzip"
	"context"
	"encoding/gob"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mudassarm30/kube-ai/internal/bundle"
	"github.com/mudassarm30/kube-ai/internal/paths"
)

const FileName = "okf.index"
const formatVersion = 2

type Doc struct {
	ID, Type, Title, Description, Tool, Version string
	Path                                        string // relative to the bundle folder
	Len                                         int
}

type Posting struct {
	Doc int32
	TF  uint16
}

type Index struct {
	Format     int
	Bundle     string
	Docs       []Doc
	Postings   map[string][]Posting
	AvgLen     float64
	EmbedModel string
	Vectors    [][]int8 // normalized vectors quantized to int8 (scale 127)
}

var tokenRe = regexp.MustCompile(`[a-z0-9][a-z0-9\-]*`)

var stop = map[string]bool{"the": true, "a": true, "an": true, "to": true, "of": true, "and": true, "in": true,
	"on": true, "for": true, "is": true, "it": true, "this": true, "that": true, "with": true, "my": true,
	"me": true, "i": true, "how": true, "do": true, "can": true, "be": true, "please": true, "what": true,
	"you": true, "are": true, "or": true, "if": true, "as": true, "by": true, "from": true, "at": true, "use": true}

func Tokens(s string) []string {
	var out []string
	for _, t := range tokenRe.FindAllString(strings.ToLower(s), -1) {
		if !stop[t] && len(t) < 40 {
			out = append(out, t)
		}
	}
	return out
}

// Embedder turns texts into normalized vectors; nil when no embedding model is installed.
type Embedder func(ctx context.Context, texts []string) ([][]float32, error)

// Build indexes one bundle folder and writes its okf.index.
func Build(ctx context.Context, folder string, embed Embedder, embedModel string) (*Index, error) {
	dir := filepath.Join(paths.Bundles(), folder)
	concepts, err := bundle.LoadAll([]string{folder})
	if err != nil {
		return nil, err
	}
	ix := &Index{Format: formatVersion, Bundle: folder, Postings: map[string][]Posting{}}
	total := 0
	var texts []string
	for i, c := range concepts {
		rel, _ := filepath.Rel(dir, c.Path)
		// title and description weigh more than the body
		toks := Tokens(strings.Repeat(c.Title+" "+c.Description+" ", 3) + c.Body)
		tf := map[string]int{}
		for _, t := range toks {
			tf[t]++
		}
		for t, n := range tf {
			if n > math.MaxUint16 {
				n = math.MaxUint16
			}
			ix.Postings[t] = append(ix.Postings[t], Posting{Doc: int32(i), TF: uint16(n)})
		}
		ix.Docs = append(ix.Docs, Doc{ID: c.ID, Type: c.Type, Title: c.Title, Description: c.Description,
			Tool: c.Tool, Version: c.Version, Path: rel, Len: len(toks)})
		total += len(toks)
		texts = append(texts, embedText(c))
	}
	if len(ix.Docs) > 0 {
		ix.AvgLen = float64(total) / float64(len(ix.Docs))
	}
	if embed != nil && len(texts) > 0 {
		vecs, err := embed(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("semantic vectors: %w", err)
		}
		ix.EmbedModel = embedModel
		for _, v := range vecs {
			ix.Vectors = append(ix.Vectors, quantize(v))
		}
	}
	return ix, save(filepath.Join(dir, FileName), ix)
}

func embedText(c bundle.Concept) string {
	words := strings.Fields(c.Body)
	if len(words) > 90 { // the embedding model reads at most 512 tokens
		words = words[:90]
	}
	return c.Title + ". " + c.Description + ". " + strings.Join(words, " ")
}

func quantize(v []float32) []int8 {
	q := make([]int8, len(v))
	for i, x := range v {
		q[i] = int8(math.Max(-127, math.Min(127, math.Round(float64(x)*127))))
	}
	return q
}

func save(path string, ix *Index) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	if err := gob.NewEncoder(zw).Encode(ix); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads a bundle's index; ok is false when it is missing or from an older format.
func Load(folder string) (*Index, bool) {
	f, err := os.Open(filepath.Join(paths.Bundles(), folder, FileName))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, false
	}
	var ix Index
	if gob.NewDecoder(zr).Decode(&ix) != nil || ix.Format != formatVersion {
		return nil, false
	}
	return &ix, true
}

// Hit is one ranked concept.
type Hit struct {
	Doc    Doc
	Bundle string
	Score  float64
}

// Body reads the concept's Markdown body (without frontmatter).
func (h Hit) Body() string {
	b, err := os.ReadFile(filepath.Join(paths.Bundles(), h.Bundle, h.Doc.Path))
	if err != nil {
		return ""
	}
	s := string(b)
	if strings.HasPrefix(s, "---") {
		if end := strings.Index(s[3:], "\n---"); end >= 0 {
			s = s[3+end+4:]
		}
	}
	return strings.TrimSpace(s)
}

// FilePath is the concept's file on disk.
func (h Hit) FilePath() string { return filepath.Join(paths.Bundles(), h.Bundle, h.Doc.Path) }

type Options struct {
	K        int
	Types    map[string]bool // only these concept types; nil = all but Agent/Bundle/Eval
	QueryVec []float32       // the query's embedding, for hybrid ranking
}

// Search ranks concepts across bundles: BM25 over Kubernetes-aware expanded query
// terms, blended with cosine similarity when vectors exist, Skills boosted.
func Search(indexes []*Index, query string, o Options) []Hit {
	if o.K == 0 {
		o.K = 8
	}
	terms := Expand(Tokens(query))
	var hits []Hit
	for _, ix := range indexes {
		n := float64(len(ix.Docs))
		if n == 0 {
			continue
		}
		scores := make([]float64, len(ix.Docs))
		for _, t := range terms {
			ps := ix.Postings[t.term]
			if len(ps) == 0 {
				continue
			}
			idf := math.Log(1 + (n-float64(len(ps))+0.5)/(float64(len(ps))+0.5))
			for _, p := range ps {
				f := float64(p.TF)
				d := ix.Docs[p.Doc]
				scores[p.Doc] += t.weight * idf * f * 2.2 / (f + 1.2*(0.25+0.75*float64(d.Len)/ix.AvgLen))
			}
		}
		useVec := len(o.QueryVec) > 0 && len(ix.Vectors) == len(ix.Docs)
		var maxBM float64
		for _, s := range scores {
			maxBM = math.Max(maxBM, s)
		}
		for i, d := range ix.Docs {
			if !allowed(d.Type, o.Types) {
				continue
			}
			s := 0.0
			if maxBM > 0 {
				s = scores[i] / maxBM // 0..1 within this bundle
			}
			if useVec {
				s = 0.55*s + 0.45*math.Max(0, cosine(o.QueryVec, ix.Vectors[i]))
			}
			switch d.Type {
			case "Skill":
				s *= 1.3 // a distilled procedure beats the raw page it came from
			case "Lesson":
				s *= 1.5 // what kube learned from its own mistakes comes first
			}
			if s > 0.05 {
				hits = append(hits, Hit{Doc: d, Bundle: ix.Bundle, Score: s})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > o.K {
		hits = hits[:o.K]
	}
	return hits
}

func allowed(t string, only map[string]bool) bool {
	if only != nil {
		return only[t]
	}
	return t != "Agent" && t != "Bundle" && t != "Eval"
}

func cosine(q []float32, v []int8) float64 {
	if len(q) != len(v) {
		return 0
	}
	var dot float64
	for i := range q {
		dot += float64(q[i]) * float64(v[i])
	}
	return dot / 127
}

// Excerpt returns the part of body, at most size characters, that best matches the
// query: when a page must be cut to fit a small model, keep the relevant passage, not
// the beginning of the page.
func Excerpt(body, query string, size int) string {
	if len(body) <= size {
		return body
	}
	weights := map[string]float64{}
	for _, t := range Expand(Tokens(query)) {
		weights[t.term] = t.weight
	}
	lines := strings.Split(body, "\n")
	lineTerms := make([][]string, len(lines))
	for i, l := range lines {
		for _, t := range Tokens(l) {
			if weights[t] > 0 {
				lineTerms[i] = append(lineTerms[i], t)
			}
		}
	}
	// score a window by the distinct query terms it covers (plus a little for repeats),
	// so one term repeated on many lines does not beat a passage that covers the request
	best, bestScore := 0, -1.0
	for start := 0; start < len(lines); start++ {
		n, hits := 0, 0
		covered := map[string]bool{}
		for j := start; j < len(lines) && n+len(lines[j])+1 <= size; j++ {
			n += len(lines[j]) + 1
			for _, t := range lineTerms[j] {
				covered[t] = true
				hits++
			}
		}
		score := 0.05 * float64(hits)
		for t := range covered {
			score += weights[t]
		}
		if score > bestScore {
			best, bestScore = start, score
		}
	}
	var out strings.Builder
	if best > 0 {
		out.WriteString("[…]\n")
	}
	for j := best; j < len(lines) && out.Len()+len(lines[j])+1 <= size; j++ {
		out.WriteString(lines[j])
		out.WriteByte('\n')
	}
	return out.String() + "[…]"
}

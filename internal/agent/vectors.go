package agent

import (
	"context"
	"time"

	"github.com/mudassarm30/kube-ai/internal/localmodel"
	"github.com/mudassarm30/kube-ai/internal/okfindex"
)

// QueryVector embeds the prompt with the brain's embedding model when the indexes
// carry vectors; otherwise search runs on BM25 and the Kubernetes vocabulary alone.
func QueryVector(indexes []*okfindex.Index, prompt string) []float32 {
	has := false
	for _, ix := range indexes {
		if ix.EmbedModel != "" {
			has = true
			break
		}
	}
	if !has {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, err := localmodel.Embed(ctx, []string{prompt})
	if err != nil || len(v) == 0 {
		return nil
	}
	return v[0]
}

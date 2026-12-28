package llm

import (
	"context"
	"errors"
	"time"
)

// Rerank normalizes Cohere and vLLM scores. Never invent zero relevance when
// the provider changes its protocol: the calibrated floor would hide hits.
func (c *Client) Rerank(ctx context.Context, role Role, query string, docs []string, topN int) ([]Rank, error) {
	topN = min(len(docs), topN)
	if topN <= 0 {
		return []Rank{}, nil
	}
	m, err := c.Resolve(role)
	if err != nil {
		return nil, err
	}
	switch m.Type {
	case "passthrough_reranker":
		ranks := make([]Rank, topN)
		for i := range ranks {
			ranks[i] = Rank{Index: i, Score: 1}
		}
		return ranks, nil
	case "cohere_azure", "vllm_rerank":
	default:
		return nil, errors.New("configured role is not a reranker")
	}
	if m.Instruction != "" {
		query = m.Instruction + "\n\nQuery: " + query
	}
	r, err := jsonRequest(m, "rerank", map[string]any{"model": m.Model, "query": query, "documents": docs, "top_n": topN})
	if err != nil {
		return nil, err
	}
	// A failure turns reranking off for all chats for a while, so a short rate
	// limit is worth another try. A local reranker has no rate limit.
	r.attempts, r.timeoutRetries = 1, 0
	if m.Type == "cohere_azure" {
		r.attempts = 3
	}
	if m.RequestTimeout > 0 {
		r.timeout = time.Duration(m.RequestTimeout * float64(time.Second))
	}
	var out struct {
		Results []struct {
			Index     *int
			Score     *float64
			Relevance *float64 `json:"relevance_score"`
		}
	}
	if err := c.post(ctx, m, r, &out); err != nil {
		return nil, err
	}
	if out.Results == nil {
		return nil, errors.New("missing rerank results")
	}
	ranks := make([]Rank, 0, topN)
	seen := make(map[int]bool, len(out.Results))
	for _, entry := range out.Results {
		score := entry.Relevance
		if score == nil {
			score = entry.Score
		}
		if score == nil || entry.Index == nil || *entry.Index < 0 || *entry.Index >= len(docs) || seen[*entry.Index] {
			return nil, errors.New("invalid rerank result")
		}
		seen[*entry.Index] = true
		ranks = append(ranks, Rank{Index: *entry.Index, Score: *score})
		if len(ranks) == topN {
			break
		}
	}
	return ranks, nil
}

type Rank struct {
	Index int
	Score float64
}

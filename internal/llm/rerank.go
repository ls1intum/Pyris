package llm

import (
	"context"
	"errors"
	"time"
)

// Rerank normalizes Cohere and vLLM scores. Never invent zero relevance when
// the provider changes its protocol: the calibrated floor would hide hits.
func (c *Client) Rerank(ctx context.Context, role Role, query string, documents []string, topN int) ([]RankedDocument, error) {
	topN = min(len(documents), topN)
	if topN <= 0 {
		return []RankedDocument{}, nil
	}
	model, err := c.Resolve(role)
	if err != nil {
		return nil, err
	}
	switch model.Type {
	case "passthrough_reranker":
		ranks := make([]RankedDocument, topN)
		for i := range ranks {
			ranks[i] = RankedDocument{Index: i, Score: 1}
		}
		return ranks, nil
	case "cohere_azure", "vllm_rerank":
	default:
		return nil, errors.New("configured role is not a reranker")
	}
	if model.Instruction != "" {
		query = model.Instruction + "\n\nQuery: " + query
	}
	request, err := jsonRequest(model, "rerank", map[string]any{"model": model.Model, "query": query, "documents": documents, "top_n": topN})
	if err != nil {
		return nil, err
	}
	// A failure turns reranking off for all chats for a while, so a short rate
	// limit is worth another try. A local reranker has no rate limit.
	request.attempts, request.timeoutRetries = 1, 0
	if model.Type == "cohere_azure" {
		request.attempts = 3
	}
	if model.RequestTimeout > 0 {
		request.timeout = time.Duration(model.RequestTimeout * float64(time.Second))
	}
	var reply struct {
		Results []struct {
			Index     *int
			Score     *float64
			Relevance *float64 `json:"relevance_score"`
		}
	}
	if err := c.postJSON(ctx, model, request, &reply); err != nil {
		return nil, err
	}
	if reply.Results == nil {
		return nil, errors.New("missing rerank results")
	}
	ranks := make([]RankedDocument, 0, topN)
	seen := make(map[int]bool, len(reply.Results))
	for _, entry := range reply.Results {
		score := entry.Relevance
		if score == nil {
			score = entry.Score
		}
		if score == nil || entry.Index == nil || *entry.Index < 0 || *entry.Index >= len(documents) || seen[*entry.Index] {
			return nil, errors.New("invalid rerank result")
		}
		seen[*entry.Index] = true
		ranks = append(ranks, RankedDocument{Index: *entry.Index, Score: *score})
		if len(ranks) == topN {
			break
		}
	}
	return ranks, nil
}

type RankedDocument struct {
	Index int
	Score float64
}

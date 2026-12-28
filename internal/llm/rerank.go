package llm

// This file sorts texts by their relevance to a query.

import (
	"context"
	"errors"
	"time"
)

// Rerank returns at most topN documents with their scores, in the order of the
// provider, which is best first.
//
// A model of the type passthrough_reranker keeps the given order and sends
// nothing. A reply that does not fit the request is an error. If a missing
// score became zero, the search would drop good results without anyone
// noticing.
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
	// A failure turns reranking off for all chats for a while, see
	// internal/search. A short rate limit is therefore worth another attempt. A
	// local reranker has no rate limit.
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

// RankedDocument is one result of [Client.Rerank].
type RankedDocument struct {
	// Index is the position in the list of documents.
	Index int
	// Score is the relevance. The scale depends on the model, so scores of
	// different models cannot be compared.
	Score float64
}

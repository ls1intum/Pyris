package llm

// This file turns texts into vectors.

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"

	"github.com/tiktoken-go/tokenizer"
)

// cloudTokenizer loads the vocabulary of the OpenAI embedding models at the
// first use. Only the cloud path needs it. Other servers expect plain text and
// have their own tokenizer.
var cloudTokenizer = sync.OnceValues(func() (tokenizer.Codec, error) { return tokenizer.Get(tokenizer.Cl100kBase) })

// Embed returns one vector for each text, in the same order.
//
// Set isQuery for the question of a user. The model entry can then add an
// instruction, which must not be part of stored texts. texts is not changed.
//
// An embedding is only comparable with others of the same model.
func (c *Client) Embed(ctx context.Context, role Role, texts []string, isQuery bool) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	model, err := c.Resolve(role)
	if err != nil {
		return nil, err
	}
	if isQuery && model.RetrievalInstruction != "" {
		texts = slices.Clone(texts)
		for i := range texts {
			texts[i] = model.RetrievalInstruction + texts[i]
		}
	}
	switch model.Type {
	case "ollama":
		request, err := jsonRequest(model, "embed", map[string]any{"model": model.Model, "input": texts, "options": model.Options})
		if err != nil {
			return nil, err
		}
		var reply struct{ Embeddings [][]float32 }
		if err := c.postJSON(ctx, model, request, &reply); err != nil {
			return nil, err
		}
		if len(reply.Embeddings) != len(texts) {
			return nil, errors.New("embedding count mismatch")
		}
		return reply.Embeddings, nil
	case "openai_embedding":
		if model.BaseURL != "" {
			var result [][]float32
			for batch := range slices.Chunk(texts, 1000) {
				vectors, err := c.requestEmbeddings(ctx, model, batch, len(batch))
				if err != nil {
					return nil, err
				}
				result = append(result, vectors...)
			}
			return result, nil
		}
	case "azure_embedding":
	default:
		return nil, errors.New("configured role is not an embedding model")
	}
	return c.embedInChunks(ctx, model, texts)
}

// requestEmbeddings sends one request in the OpenAI format. input is a list of
// texts, a list of token lists, or a single text. count is the number of
// vectors that must come back.
//
// The provider can return the vectors in another order. A missing vector, a
// second one for the same text or one of another length is an error, because it
// would silently damage the search index.
func (c *Client) requestEmbeddings(ctx context.Context, model Model, input any, count int) ([][]float32, error) {
	request, err := jsonRequest(model, "embeddings", map[string]any{"model": model.Model, "input": input, "encoding_format": "float"})
	if err != nil {
		return nil, err
	}
	var reply struct {
		Data []struct {
			Index     *int
			Embedding []float32
		}
	}
	if err := c.postJSON(ctx, model, request, &reply); err != nil {
		return nil, err
	}
	if len(reply.Data) != count {
		return nil, errors.New("embedding count mismatch")
	}
	vectors := make([][]float32, count)
	for i, entry := range reply.Data {
		if entry.Index != nil {
			i = *entry.Index
		}
		if i < 0 || i >= count || vectors[i] != nil || len(entry.Embedding) == 0 || len(entry.Embedding) != len(reply.Data[0].Embedding) {
			return nil, errors.New("invalid embedding result")
		}
		vectors[i] = entry.Embedding
	}
	return vectors, nil
}

// embedInChunks handles texts that are longer than the limit of the OpenAI
// models, 8191 tokens. It splits them, embeds the parts and combines the
// vectors.
//
// The vector of a long text is the mean of its parts, weighted by their number
// of tokens and scaled to length 1. A short text keeps the vector of the
// provider unchanged. This is how the Python library did it. Another method
// would not fit the vectors that are already stored.
func (c *Client) embedInChunks(ctx context.Context, model Model, texts []string) ([][]float32, error) {
	codec, err := cloudTokenizer()
	if err != nil {
		return nil, err
	}
	var chunks [][]uint
	offsets := make([]int, len(texts)+1)
	for i, text := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tokenIDs, _, err := codec.Encode(text)
		if err != nil {
			return nil, err
		}
		for part := range slices.Chunk(tokenIDs, 8191) {
			chunks = append(chunks, part)
		}
		offsets[i+1] = len(chunks)
	}
	var vectors [][]float32
	for start := 0; start < len(chunks); {
		// One request may contain 300000 tokens. The number of parts is limited
		// to 1000.
		end, tokenCount := start, 0
		for end < len(chunks) && end-start < 1000 && tokenCount+len(chunks[end]) <= 300000 {
			tokenCount += len(chunks[end])
			end++
		}
		batch, err := c.requestEmbeddings(ctx, model, chunks[start:end], end-start)
		if err != nil {
			return nil, err
		}
		vectors = append(vectors, batch...)
		start = end
	}
	result := make([][]float32, len(texts))
	var empty []float32
	for i := range texts {
		start, end := offsets[i], offsets[i+1]
		switch end - start {
		case 0:
			// An empty text has no tokens. The provider still has a vector for
			// it, which is requested once.
			if empty == nil {
				batch, err := c.requestEmbeddings(ctx, model, "", 1)
				if err != nil {
					return nil, err
				}
				empty = batch[0]
			}
			result[i] = empty
		case 1:
			result[i] = vectors[start]
		default:
			mean := make([]float64, len(vectors[start]))
			for j := start; j < end; j++ {
				if len(vectors[j]) != len(mean) {
					return nil, errors.New("inconsistent embedding dimensions")
				}
				for dimension, value := range vectors[j] {
					mean[dimension] += float64(value) * float64(len(chunks[j]))
				}
			}
			var square float64
			for _, value := range mean {
				square += value * value
			}
			norm := math.Sqrt(square)
			if norm == 0 {
				return nil, errors.New("zero length combined embedding")
			}
			result[i] = make([]float32, len(mean))
			for dimension, value := range mean {
				result[i][dimension] = float32(value / norm)
			}
		}
	}
	return result, nil
}

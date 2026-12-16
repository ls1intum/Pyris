package llm

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"

	"github.com/tiktoken-go/tokenizer"
)

// Load the vocabulary only on the cloud path. Custom endpoints (including
// local embedding servers) expect raw strings and use their own tokenizer.
var cloudTokenizer = sync.OnceValues(func() (tokenizer.Codec, error) { return tokenizer.Get(tokenizer.Cl100kBase) })

func (c *Client) Embed(ctx context.Context, role Role, texts []string, query bool) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	m, err := c.Resolve(role)
	if err != nil {
		return nil, err
	}
	if query && m.RetrievalInstruction != "" {
		texts = slices.Clone(texts)
		for i := range texts {
			texts[i] = m.RetrievalInstruction + texts[i]
		}
	}
	switch m.Type {
	case "ollama":
		r, err := jsonRequest(m, "embed", map[string]any{"model": m.Model, "input": texts, "options": m.Options})
		if err != nil {
			return nil, err
		}
		var out struct{ Embeddings [][]float32 }
		if err := c.post(ctx, m, r, &out); err != nil {
			return nil, err
		}
		if len(out.Embeddings) != len(texts) {
			return nil, errors.New("embedding count mismatch")
		}
		return out.Embeddings, nil
	case "openai_embedding":
		if m.BaseURL != "" {
			var result [][]float32
			for batch := range slices.Chunk(texts, 1000) {
				vectors, err := c.embeddings(ctx, m, batch, len(batch))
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
	return c.cloudEmbeddings(ctx, m, texts)
}

func (c *Client) embeddings(ctx context.Context, m Model, input any, count int) ([][]float32, error) {
	r, err := jsonRequest(m, "embeddings", map[string]any{"model": m.Model, "input": input, "encoding_format": "float"})
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			Index     *int
			Embedding []float32
		}
	}
	if err := c.post(ctx, m, r, &out); err != nil {
		return nil, err
	}
	if len(out.Data) != count {
		return nil, errors.New("embedding count mismatch")
	}
	vectors := make([][]float32, count)
	for i, entry := range out.Data {
		if entry.Index != nil {
			i = *entry.Index
		}
		if i < 0 || i >= count || vectors[i] != nil || len(entry.Embedding) == 0 || len(entry.Embedding) != len(out.Data[0].Embedding) {
			return nil, errors.New("invalid embedding result")
		}
		vectors[i] = entry.Embedding
	}
	return vectors, nil
}

// Match the Python OpenAIEmbeddings length-safe path. A long document is
// represented by the normalized, token-weighted mean of its chunk vectors.
// Single chunks keep the provider vector unchanged.
func (c *Client) cloudEmbeddings(ctx context.Context, m Model, texts []string) ([][]float32, error) {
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
		ids, _, err := codec.Encode(text)
		if err != nil {
			return nil, err
		}
		for part := range slices.Chunk(ids, 8191) {
			chunks = append(chunks, part)
		}
		offsets[i+1] = len(chunks)
	}
	var vectors [][]float32
	for start := 0; start < len(chunks); {
		end, n := start, 0
		for end < len(chunks) && end-start < 1000 && n+len(chunks[end]) <= 300000 {
			n += len(chunks[end])
			end++
		}
		batch, err := c.embeddings(ctx, m, chunks[start:end], end-start)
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
			if empty == nil {
				batch, err := c.embeddings(ctx, m, "", 1)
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
				for k, v := range vectors[j] {
					mean[k] += float64(v) * float64(len(chunks[j]))
				}
			}
			var square float64
			for _, v := range mean {
				square += v * v
			}
			norm := math.Sqrt(square)
			if norm == 0 {
				return nil, errors.New("zero length combined embedding")
			}
			result[i] = make([]float32, len(mean))
			for k, v := range mean {
				result[i][k] = float32(v / norm)
			}
		}
	}
	return result, nil
}

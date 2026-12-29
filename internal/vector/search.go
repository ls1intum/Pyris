package vector

// This file finds rows.

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
	"google.golang.org/grpc/status"
)

// Query describes a search.
type Query struct {
	Filter Filter
	// Limit is the largest number of rows. It must be set.
	Limit int
	// Offset skips this number of rows at the beginning.
	Offset int
	// Autocut ends the result after this number of large drops of the score.
	// Zero turns it off.
	Autocut int
	// Properties are the properties to return.
	Properties []string
	// Hybrid sorts the rows by relevance. Without it, all rows that match the
	// filter are found, in no useful order.
	Hybrid *Hybrid
}

// Hybrid combines keyword search with a search by meaning.
type Hybrid struct {
	Query string
	// Vector is the vector of the question. If it is empty, Alpha must be 0.
	Vector []float32
	// Alpha is the weight of the vector: 0 means only keywords, 1 means only
	// the vector.
	Alpha float64
	// Properties are the properties for the keyword search.
	Properties []string
}

// Hit is a row that was found.
type Hit struct {
	ID string
	// Score is the relevance. It is zero without [Query].Hybrid.
	Score float64
	// Properties contains the requested properties. The types are those of
	// [scalarValue]. A missing value is nil.
	Properties map[string]any
}

// Search returns the rows of a collection that match query. It creates the
// collections first if necessary.
func (c *Client) Search(ctx context.Context, collection string, query Query) ([]Hit, error) {
	if err := c.EnsureSchema(ctx); err != nil {
		return nil, err
	}
	return c.search(ctx, collection, query, "")
}

// search runs a query. after continues a scan behind this ID and is empty for
// an ordinary search.
func (c *Client) search(ctx context.Context, collection string, query Query, after string) ([]Hit, error) {
	if c.rpcError != nil {
		return nil, c.rpcError
	}
	request := &weaviate.SearchRequest{
		Collection:  collection,
		Uses_127Api: true,
		Filters:     query.Filter.request,
		Limit:       uint32(query.Limit),
		Offset:      uint32(query.Offset),
		Autocut:     uint32(query.Autocut),
		After:       after,
		Properties: &weaviate.PropertiesRequest{
			NonRefProperties: query.Properties,
		},
		Metadata: &weaviate.MetadataRequest{Uuid: true, Score: query.Hybrid != nil},
	}
	if hybrid := query.Hybrid; hybrid != nil {
		alpha := float32(hybrid.Alpha)
		request.HybridSearch = &weaviate.Hybrid{
			Query:         hybrid.Query,
			Properties:    hybrid.Properties,
			AlphaParam:    &alpha,
			UseAlphaParam: true,
			// Both scores are scaled to the same range before they are added.
			FusionType: weaviate.Hybrid_FUSION_TYPE_RELATIVE_SCORE,
		}
		if len(hybrid.Vector) != 0 {
			encoded := make([]byte, len(hybrid.Vector)*4)
			for i, value := range hybrid.Vector {
				binary.LittleEndian.PutUint32(encoded[i*4:], math.Float32bits(value))
			}
			request.HybridSearch.Vectors = []*weaviate.Vectors{
				{Type: weaviate.Vectors_VECTOR_TYPE_SINGLE_FP32, VectorBytes: encoded},
			}
		}
	}
	var reply *weaviate.SearchReply
	search := func() error {
		return retry(ctx, func() error {
			callCtx, cancel := c.rpcContext(ctx)
			defer cancel()
			var err error
			reply, err = c.rpc.Search(callCtx, request)
			return err
		})
	}
	err := search()
	if after == "" && err != nil && strings.Contains(status.Convert(err).Message(), "could not find class "+collection+" in schema") {
		// If the database was replaced while Pyris was running, the collections
		// are created again, so that Artemis can send its data again.
		c.schemaMu.Lock()
		c.schemaReady = false
		c.schemaMu.Unlock()
		if err = c.EnsureSchema(ctx); err == nil {
			err = search()
		}
	}
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", collection, err)
	}

	hits := make([]Hit, 0, len(reply.GetResults()))
	for _, result := range reply.GetResults() {
		metadata := result.GetMetadata()
		id := metadata.GetId()
		if id == "" {
			parsed, err := uuid.FromBytes(metadata.GetIdAsBytes())
			if err != nil {
				return nil, fmt.Errorf("invalid UUID in %s search: %w", collection, err)
			}
			id = parsed.String()
		}
		stored := result.GetProperties().GetNonRefProps().GetFields()
		properties := make(map[string]any, len(stored))
		for name, storedValue := range stored {
			properties[name] = scalarValue(storedValue)
		}
		hits = append(hits, Hit{ID: id, Score: float64(metadata.GetScore()), Properties: properties})
	}
	return hits, nil
}

// DistinctInts returns the different values of an integer property, at most
// limit. Weaviate also counts the rows of each value, but only approximately.
// The caller has to read the rows for an exact number.
func (c *Client) DistinctInts(ctx context.Context, collection, property string, filter Filter, limit int) ([]int, error) {
	if c.rpcError != nil {
		return nil, c.rpcError
	}
	maximum := uint32(limit)
	request := &weaviate.AggregateRequest{
		Collection:   collection,
		ObjectsCount: true,
		GroupBy:      &weaviate.AggregateRequest_GroupBy{Property: property},
		Filters:      filter.request,
		Limit:        &maximum,
	}
	var reply *weaviate.AggregateReply
	if err := retry(ctx, func() error {
		callCtx, cancel := c.rpcContext(ctx)
		defer cancel()
		var err error
		reply, err = c.rpc.Aggregate(callCtx, request)
		return err
	}); err != nil {
		return nil, fmt.Errorf("group %s by %s: %w", collection, property, err)
	}
	groups := reply.GetGroupedResults().GetGroups()
	values := make([]int, 0, len(groups))
	for _, group := range groups {
		switch value := group.GetGroupedBy().GetValue().(type) {
		case *weaviate.AggregateReply_Group_GroupedBy_Int:
			values = append(values, int(value.Int))
		// Weaviate 1.37.9 can return an integer as a floating-point number
		// here.
		case *weaviate.AggregateReply_Group_GroupedBy_Number:
			values = append(values, int(value.Number))
		}
	}
	return values, nil
}

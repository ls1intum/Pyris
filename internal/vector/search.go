package vector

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

type Query struct {
	Filter     Filter
	Limit      int
	Offset     int
	Autocut    int
	Properties []string
	Hybrid     *Hybrid
}

type Hybrid struct {
	Query      string
	Vector     []float32
	Alpha      float64
	Properties []string
}

type Hit struct {
	ID         string
	Score      float64
	Properties map[string]any
}

func (c *Client) Search(ctx context.Context, collection string, query Query) ([]Hit, error) {
	if err := c.EnsureSchema(ctx); err != nil {
		return nil, err
	}
	return c.search(ctx, collection, query, "")
}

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
			FusionType:    weaviate.Hybrid_FUSION_TYPE_RELATIVE_SCORE,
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
		// If Weaviate was replaced while Pyris kept running, recover the
		// missing collections so Artemis can upload its data again.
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

// GroupInts lists distinct values of an integer property. Counts from grouped
// aggregations are approximate in Weaviate, so callers fetch rows for counting.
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
		case *weaviate.AggregateReply_Group_GroupedBy_Number:
			// Weaviate 1.37.9's object-store aggregation can return integer
			// properties in the protobuf's Number arm.
			values = append(values, int(value.Number))
		}
	}
	return values, nil
}

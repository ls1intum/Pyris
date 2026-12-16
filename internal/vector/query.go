package vector

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
	"google.golang.org/grpc/status"
)

// Filter describes the predicates accepted by Weaviate for searches and deletes.
type Filter struct {
	request *weaviate.Filters
}

func Equal(field string, value any) Filter {
	return comparison(weaviate.Filters_OPERATOR_EQUAL, field, value)
}

func ContainsAny(field string, values []int) Filter {
	return comparison(weaviate.Filters_OPERATOR_CONTAINS_ANY, field, values)
}

func ContainsNone(field string, values []int) Filter {
	return comparison(weaviate.Filters_OPERATOR_CONTAINS_NONE, field, values)
}

func LessThanEqual(field string, value any) Filter {
	return comparison(weaviate.Filters_OPERATOR_LESS_THAN_EQUAL, field, value)
}

func GreaterThan(field string, value any) Filter {
	return comparison(weaviate.Filters_OPERATOR_GREATER_THAN, field, value)
}

func IDIn(ids []string) Filter {
	return comparison(weaviate.Filters_OPERATOR_CONTAINS_ANY, "_id", ids)
}

func IDNotIn(ids []string) Filter {
	return comparison(weaviate.Filters_OPERATOR_CONTAINS_NONE, "_id", ids)
}

func comparison(operator weaviate.Filters_Operator, property string, value any) Filter {
	f := &weaviate.Filters{
		Operator: operator,
		Target:   &weaviate.FilterTarget{Target: &weaviate.FilterTarget_Property{Property: property}},
	}
	switch value := value.(type) {
	case string:
		f.TestValue = &weaviate.Filters_ValueText{ValueText: value}
	case time.Time:
		f.TestValue = &weaviate.Filters_ValueText{ValueText: value.UTC().Format(time.RFC3339Nano)}
	case int:
		f.TestValue = &weaviate.Filters_ValueInt{ValueInt: int64(value)}
	case float64:
		f.TestValue = &weaviate.Filters_ValueNumber{ValueNumber: value}
	case bool:
		f.TestValue = &weaviate.Filters_ValueBoolean{ValueBoolean: value}
	case []int:
		integers := make([]int64, len(value))
		for i, number := range value {
			integers[i] = int64(number)
		}
		f.TestValue = &weaviate.Filters_ValueIntArray{ValueIntArray: &weaviate.IntArray{Values: integers}}
	case []string:
		f.TestValue = &weaviate.Filters_ValueTextArray{ValueTextArray: &weaviate.TextArray{Values: value}}
	default:
		panic(fmt.Sprintf("unsupported type %T for Weaviate property %s", value, property))
	}
	return Filter{f}
}

func And(filters ...Filter) Filter {
	return joinFilters(weaviate.Filters_OPERATOR_AND, filters)
}

func Or(filters ...Filter) Filter {
	return joinFilters(weaviate.Filters_OPERATOR_OR, filters)
}

func joinFilters(operator weaviate.Filters_Operator, filters []Filter) Filter {
	predicates := make([]*weaviate.Filters, 0, len(filters))
	for _, filter := range filters {
		if filter.request != nil {
			predicates = append(predicates, filter.request)
		}
	}
	switch len(predicates) {
	case 0:
		return Filter{}
	case 1:
		return Filter{predicates[0]}
	default:
		return Filter{&weaviate.Filters{Operator: operator, Filters: predicates}}
	}
}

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
	if err := c.Ensure(ctx); err != nil {
		return nil, err
	}
	return c.search(ctx, collection, query, "")
}

func (c *Client) search(ctx context.Context, collection string, query Query, after string) ([]Hit, error) {
	if c.rpcErr != nil {
		return nil, c.rpcErr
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
	if h := query.Hybrid; h != nil {
		alpha := float32(h.Alpha)
		request.HybridSearch = &weaviate.Hybrid{
			Query:         h.Query,
			Properties:    h.Properties,
			AlphaParam:    &alpha,
			UseAlphaParam: true,
			FusionType:    weaviate.Hybrid_FUSION_TYPE_RELATIVE_SCORE,
		}
		if len(h.Vector) != 0 {
			data := make([]byte, len(h.Vector)*4)
			for i, value := range h.Vector {
				binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(value))
			}
			request.HybridSearch.Vectors = []*weaviate.Vectors{
				{Type: weaviate.Vectors_VECTOR_TYPE_SINGLE_FP32, VectorBytes: data},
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
		c.schemasMu.Lock()
		c.schemaReady = false
		c.schemasMu.Unlock()
		if err = c.Ensure(ctx); err == nil {
			err = search()
		}
	}
	if err != nil {
		return nil, fmt.Errorf("search %s: %w", collection, err)
	}

	hits := make([]Hit, 0, len(reply.GetResults()))
	for _, result := range reply.GetResults() {
		meta := result.GetMetadata()
		id := meta.GetId()
		if id == "" {
			parsed, err := uuid.FromBytes(meta.GetIdAsBytes())
			if err != nil {
				return nil, fmt.Errorf("invalid UUID in %s search: %w", collection, err)
			}
			id = parsed.String()
		}
		props := result.GetProperties().GetNonRefProps().GetFields()
		properties := make(map[string]any, len(props))
		for name, prop := range props {
			properties[name] = scalar(prop)
		}
		hits = append(hits, Hit{ID: id, Score: float64(meta.GetScore()), Properties: properties})
	}
	return hits, nil
}

func scalar(prop *weaviate.Value) any {
	switch v := prop.GetKind().(type) {
	case *weaviate.Value_TextValue:
		return v.TextValue
	case *weaviate.Value_IntValue:
		return int(v.IntValue)
	case *weaviate.Value_NumberValue:
		return v.NumberValue
	case *weaviate.Value_DateValue:
		return v.DateValue
	case *weaviate.Value_BoolValue:
		return v.BoolValue
	case *weaviate.Value_UuidValue:
		return v.UuidValue
	default:
		// All primitive properties in the Pyris collections are scalars.
		return nil
	}
}

// GroupInts lists distinct values of an integer property. Counts from grouped
// aggregations are approximate in Weaviate, so callers fetch rows for counting.
func (c *Client) GroupInts(ctx context.Context, collection, property string, filter Filter, limit int) ([]int, error) {
	if c.rpcErr != nil {
		return nil, c.rpcErr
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

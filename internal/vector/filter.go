package vector

import (
	"fmt"
	"time"

	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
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

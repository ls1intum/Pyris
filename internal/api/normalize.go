package api

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Compatibility annotations live next to their wire properties in OpenAPI.
// Only the DTOs that previously enabled populate_by_name have legacy aliases.
// Full validation is delegated to the JSON Schema validator after coercion.
type shape struct {
	Ref        string            `json:"$ref"`
	Type       string            `json:"type"`
	Alias      string            `json:"x-pyris-alias"`
	Aware      bool              `json:"x-pyris-aware"`
	Format     string            `json:"format"`
	Const      string            `json:"const"`
	Default    any               `json:"default"`
	Items      *shape            `json:"items"`
	Properties map[string]*shape `json:"properties"`
	AnyOf      []*shape          `json:"anyOf"`

	validator    *jsonschema.Schema
	textFallback *shape
}

type definitions map[string]*shape

// Preserve 64-bit Artemis IDs in open-ended objects. json/v2's raw-number
// example uses the same hook to avoid decoding them into float64 first.
var preserveNumbers = jsonv2.WithUnmarshalers(jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, dst *any) error {
	if d.PeekKind() != '0' {
		return errors.ErrUnsupported
	}
	value, err := d.ReadValue()
	if err == nil {
		*dst = json.Number(value)
	}
	return err
}))

func (d definitions) resolve(s *shape) *shape {
	if s.Ref != "" {
		return d[strings.TrimPrefix(s.Ref, schemaPrefix)]
	}
	return s
}

// AnyOf is used for nullable fields and for polymorphic context/message
// content. Choose the most specific object by matching its actual fields,
// since the text variant has no required properties and accepts any object.
func (d definitions) branch(s *shape, v any) *shape {
	if len(s.AnyOf) == 0 {
		return s
	}
	obj, isObject := v.(map[string]any)
	var best *shape
	bestScore := -1
	for _, candidate := range s.AnyOf {
		part := d.resolve(candidate)
		if part.Type == "null" {
			continue
		}
		if isObject && part.Type == "object" {
			score := 0
			for key, prop := range part.Properties {
				if prop.Const != "" && obj[key] == prop.Const {
					return part
				}
				_, wire := obj[key]
				_, legacy := obj[prop.Alias]
				if wire || prop.Alias != "" && legacy {
					score++
				}
			}
			if score > bestScore {
				best, bestScore = part, score
			}
		} else if best == nil {
			best = part
		}
	}
	if best == nil {
		return s
	}
	return best
}

func (d definitions) normalize(s *shape, v any) any {
	if v == nil {
		return nil
	}
	resolved := d.resolve(s)
	part := d.branch(resolved, v)
	switch part.Type {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok || len(part.Properties) == 0 {
			return v
		}
		clean := make(map[string]any, len(obj))
		for key, property := range part.Properties {
			value, present := obj[key]
			if !present && property.Alias != "" {
				value, present = obj[property.Alias]
			}
			if !present || (value == nil && key == "videoSourceType") {
				if property.Default != nil {
					clean[key] = property.Default
				}
				continue
			}
			// A bad optional cost must not discard the message or its token
			// counters. Unlike ordinary numbers, quoted amounts are invalid.
			if key == "totalCostUsd" && part == d["TokenUsageDTO"] {
				if n, ok := value.(json.Number); ok {
					if cost, err := n.Float64(); err == nil && cost >= 0 {
						clean[key] = cost
					}
				}
				continue
			}
			clean[key] = d.normalize(property, value)
		}
		// In the Python message union, malformed structured content falls
		// back to the text variant. Empty text is left out of the prompt.
		if part.textFallback != nil {
			encoded, legacy := clean["jsonContent"].(string)
			if (legacy && !json.Valid([]byte(encoded))) || part.validator.Validate(clean) != nil {
				return d.normalize(part.textFallback, obj)
			}
		}
		// Pydantic validators that depend on sibling properties.
		if part == d["GlobalSearchRequestDTO"] && clean["searchesNothing"] == true {
			clean["courseIds"] = []any{}
		}
		if part == d["ChatPipelineExecutionDTO"] && clean["lectureUnitId"] == nil {
			contexts, _ := clean["context"].([]any)
			for _, item := range contexts {
				ctx, _ := item.(map[string]any)
				if ctx["type"] != "combinedView" {
					continue
				}
				for _, field := range []string{"slides", "video"} {
					source, _ := ctx[field].(map[string]any)
					if id := source["lectureUnitId"]; id != nil {
						clean["lectureUnitId"] = id
						break
					}
				}
				break
			}
		}
		return clean
	case "array":
		if values, ok := v.([]any); ok && part.Items != nil {
			for i, item := range values {
				values[i] = d.normalize(part.Items, item)
			}
		}
	case "string":
		if part == d["ExerciseType"] {
			if str, ok := v.(string); ok {
				return strings.ReplaceAll(strings.ToUpper(str), "-", "_")
			}
		}
		if part.Format == "date-time" {
			return normalizeTime(v, s.Aware)
		}
	case "boolean":
		switch strings.ToLower(fmt.Sprint(v)) {
		case "1", "true", "yes", "y", "on", "t":
			return true
		case "0", "false", "no", "n", "off", "f":
			return false
		}
	case "number", "integer":
		var raw string
		switch val := v.(type) {
		case string:
			raw = strings.TrimSpace(val)
		case json.Number:
			raw = val.String()
		case bool:
			if val {
				return 1
			}
			return 0
		default:
			return v
		}
		if part.Type == "integer" {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
				return n
			}
			// Decimal integer spellings (including "1.0") are legal. Never
			// round a 64-bit identifier through an imprecise float.
			if n, err := strconv.ParseFloat(raw, 64); err == nil && math.Abs(n) < 1<<53 && math.Trunc(n) == n {
				return int64(n)
			}
		} else if n, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n
		}
	}
	return v
}

func normalizeTime(v any, aware bool) any {
	if str, ok := v.(string); ok && len(str) >= 10 && str[4] == '-' && str[7] == '-' {
		if len(str) > 10 && (str[10] == ' ' || str[10] == 't' || str[10] == '_') {
			str = str[:10] + "T" + str[11:]
		}
		if strings.HasSuffix(str, "z") {
			str = str[:len(str)-1] + "Z"
		}
		if t, err := time.Parse(time.RFC3339Nano, str); err == nil {
			if t.Nanosecond()%1000 != 0 || strings.Contains(str, ",") {
				return t.Truncate(time.Microsecond).Format(time.RFC3339Nano)
			}
			return str
		}
		for _, layout := range []string{"2006-01-02T15:04Z07:00", "2006-01-02T15:04Z0700", "2006-01-02T15:04:05Z0700"} {
			if t, err := time.Parse(layout, str); err == nil {
				return t.Truncate(time.Microsecond).Format(time.RFC3339Nano)
			}
		}
		if !aware {
			for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05"} {
				if t, err := time.Parse(layout, str); err == nil {
					return t.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
				}
			}
		}
		return v
	}
	// Pydantic interprets large Unix timestamps as milliseconds and rounds
	// numeric fractions to microseconds. Dividing first loses precision.
	if n, err := strconv.ParseFloat(fmt.Sprint(v), 64); err == nil && math.Abs(n) <= 253402300799999 {
		scale := int64(1_000_000)
		if math.Abs(n) > 2e10 {
			scale = 1_000
		}
		whole, fraction := math.Modf(n)
		micros := int64(whole)*scale + int64(math.Round(fraction*float64(scale)))
		return time.UnixMicro(micros).UTC().Format(time.RFC3339Nano)
	}
	return v
}

func knownField(name string) bool {
	schemas, _ := requestSchemas()
	for _, s := range schemas {
		if _, ok := s.Properties[name]; ok {
			return true
		}
	}
	return false
}

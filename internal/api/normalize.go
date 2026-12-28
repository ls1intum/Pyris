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
type schemaNode struct {
	Ref           string                 `json:"$ref"`
	Type          string                 `json:"type"`
	Alias         string                 `json:"x-pyris-alias"`
	NeedsTimeZone bool                   `json:"x-pyris-aware"`
	Format        string                 `json:"format"`
	Const         string                 `json:"const"`
	Default       any                    `json:"default"`
	Items         *schemaNode            `json:"items"`
	Properties    map[string]*schemaNode `json:"properties"`
	AnyOf         []*schemaNode          `json:"anyOf"`

	validator    *jsonschema.Schema
	textFallback *schemaNode
}

type definitions map[string]*schemaNode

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

func (d definitions) resolve(node *schemaNode) *schemaNode {
	if node.Ref != "" {
		return d[strings.TrimPrefix(node.Ref, schemaPrefix)]
	}
	return node
}

// AnyOf is used for nullable fields and for polymorphic context/message
// content. Choose the most specific object by matching its actual fields,
// since the text variant has no required properties and accepts any object.
func (d definitions) chooseVariant(node *schemaNode, value any) *schemaNode {
	if len(node.AnyOf) == 0 {
		return node
	}
	fields, isObject := value.(map[string]any)
	var best *schemaNode
	bestScore := -1
	for _, candidate := range node.AnyOf {
		variant := d.resolve(candidate)
		if variant.Type == "null" {
			continue
		}
		if isObject && variant.Type == "object" {
			score := 0
			for key, property := range variant.Properties {
				if property.Const != "" && fields[key] == property.Const {
					return variant
				}
				_, wire := fields[key]
				_, legacy := fields[property.Alias]
				if wire || property.Alias != "" && legacy {
					score++
				}
			}
			if score > bestScore {
				best, bestScore = variant, score
			}
		} else if best == nil {
			best = variant
		}
	}
	if best == nil {
		return node
	}
	return best
}

func (d definitions) normalize(node *schemaNode, input any) any {
	if input == nil {
		return nil
	}
	resolved := d.resolve(node)
	variant := d.chooseVariant(resolved, input)
	switch variant.Type {
	case "object":
		fields, ok := input.(map[string]any)
		if !ok || len(variant.Properties) == 0 {
			return input
		}
		clean := make(map[string]any, len(fields))
		for key, property := range variant.Properties {
			value, present := fields[key]
			if !present && property.Alias != "" {
				value, present = fields[property.Alias]
			}
			if !present || (value == nil && key == "videoSourceType") {
				if property.Default != nil {
					clean[key] = property.Default
				}
				continue
			}
			// A bad optional cost must not discard the message or its token
			// counters. Unlike ordinary numbers, quoted amounts are invalid.
			if key == "totalCostUsd" && variant == d["TokenUsageDTO"] {
				if parsed, ok := value.(json.Number); ok {
					if cost, err := parsed.Float64(); err == nil && cost >= 0 {
						clean[key] = cost
					}
				}
				continue
			}
			clean[key] = d.normalize(property, value)
		}
		// In the Python message union, malformed structured content falls
		// back to the text variant. Empty text is left out of the prompt.
		if variant.textFallback != nil {
			encoded, legacy := clean["jsonContent"].(string)
			if (legacy && !json.Valid([]byte(encoded))) || variant.validator.Validate(clean) != nil {
				return d.normalize(variant.textFallback, fields)
			}
		}
		// Pydantic validators that depend on sibling properties.
		if variant == d["GlobalSearchRequestDTO"] && clean["searchesNothing"] == true {
			clean["courseIds"] = []any{}
		}
		if variant == d["ChatPipelineExecutionDTO"] && clean["lectureUnitId"] == nil {
			contexts, _ := clean["context"].([]any)
			for _, item := range contexts {
				context, _ := item.(map[string]any)
				if context["type"] != "combinedView" {
					continue
				}
				for _, field := range []string{"slides", "video"} {
					source, _ := context[field].(map[string]any)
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
		if values, ok := input.([]any); ok && variant.Items != nil {
			for i, item := range values {
				values[i] = d.normalize(variant.Items, item)
			}
		}
	case "string":
		if variant == d["ExerciseType"] {
			if text, ok := input.(string); ok {
				return strings.ReplaceAll(strings.ToUpper(text), "-", "_")
			}
		}
		if variant.Format == "date-time" {
			return normalizeTime(input, node.NeedsTimeZone)
		}
	case "boolean":
		switch strings.ToLower(fmt.Sprint(input)) {
		case "1", "true", "yes", "y", "on", "t":
			return true
		case "0", "false", "no", "n", "off", "f":
			return false
		}
	case "number", "integer":
		var raw string
		switch number := input.(type) {
		case string:
			raw = strings.TrimSpace(number)
		case json.Number:
			raw = number.String()
		case bool:
			if number {
				return 1
			}
			return 0
		default:
			return input
		}
		if variant.Type == "integer" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
				return parsed
			}
			// Decimal integer spellings (including "1.0") are legal. Never
			// round a 64-bit identifier through an imprecise float.
			if parsed, err := strconv.ParseFloat(raw, 64); err == nil && math.Abs(parsed) < 1<<53 && math.Trunc(parsed) == parsed {
				return int64(parsed)
			}
		} else if parsed, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			return parsed
		}
	}
	return input
}

func normalizeTime(value any, needsTimeZone bool) any {
	if text, ok := value.(string); ok && len(text) >= 10 && text[4] == '-' && text[7] == '-' {
		if len(text) > 10 && (text[10] == ' ' || text[10] == 't' || text[10] == '_') {
			text = text[:10] + "T" + text[11:]
		}
		if strings.HasSuffix(text, "z") {
			text = text[:len(text)-1] + "Z"
		}
		if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
			if parsed.Nanosecond()%1000 != 0 || strings.Contains(text, ",") {
				return parsed.Truncate(time.Microsecond).Format(time.RFC3339Nano)
			}
			return text
		}
		for _, layout := range []string{"2006-01-02T15:04Z07:00", "2006-01-02T15:04Z0700", "2006-01-02T15:04:05Z0700"} {
			if parsed, err := time.Parse(layout, text); err == nil {
				return parsed.Truncate(time.Microsecond).Format(time.RFC3339Nano)
			}
		}
		if !needsTimeZone {
			for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05"} {
				if parsed, err := time.Parse(layout, text); err == nil {
					return parsed.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
				}
			}
		}
		return value
	}
	// Pydantic interprets large Unix timestamps as milliseconds and rounds
	// numeric fractions to microseconds. Dividing first loses precision.
	if timestamp, err := strconv.ParseFloat(fmt.Sprint(value), 64); err == nil && math.Abs(timestamp) <= 253402300799999 {
		scale := int64(1_000_000)
		if math.Abs(timestamp) > 2e10 {
			scale = 1_000
		}
		whole, fraction := math.Modf(timestamp)
		micros := int64(whole)*scale + int64(math.Round(fraction*float64(scale)))
		return time.UnixMicro(micros).UTC().Format(time.RFC3339Nano)
	}
	return value
}

func isKnownField(name string) bool {
	schemas, _ := requestSchemas()
	for _, node := range schemas {
		if _, ok := node.Properties[name]; ok {
			return true
		}
	}
	return false
}

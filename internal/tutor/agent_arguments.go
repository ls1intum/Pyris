package tutor

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type toolArguments map[string]any

func (a toolArguments) text(name string) string {
	text, _ := a[name].(string)
	return text
}

func (a toolArguments) integer(name string) int {
	number, _ := a[name].(int)
	return number
}

func (a toolArguments) optionalInt(name string) *int {
	if number, ok := a[name].(int); ok {
		return &number
	}
	return nil
}

func (a toolArguments) optionalNumber(name string) *float64 {
	if number, ok := a[name].(float64); ok {
		return &number
	}
	return nil
}

func parseToolArguments(raw string) (toolArguments, error) {
	args := toolArguments{}
	if raw == "" {
		return args, nil
	}
	decoded := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, errors.New("tool arguments must be a valid JSON object")
	}
	if decoded == nil {
		return nil, errors.New("tool arguments must be a JSON object")
	}
	for name, value := range decoded {
		var argument any
		decoder := json.NewDecoder(strings.NewReader(string(value)))
		decoder.UseNumber()
		if err := decoder.Decode(&argument); err != nil {
			return nil, err
		}
		args[name] = argument
	}
	return args, nil
}

func coerceArgument(value any, kind string) (any, bool) {
	switch kind {
	case "string":
		text, ok := value.(string)
		return text, ok
	case "integer":
		switch value := value.(type) {
		case json.Number:
			n, err := value.Int64()
			if err == nil {
				return int(n), true
			}
			decimal, err := value.Float64()
			integer := int(decimal)
			return integer, err == nil && float64(integer) == decimal
		case string:
			n, err := strconv.Atoi(strings.TrimSpace(value))
			return n, err == nil
		case bool:
			if value {
				return 1, true
			}
			return 0, true
		}
	case "number":
		switch value := value.(type) {
		case json.Number:
			n, err := value.Float64()
			return n, err == nil
		case string:
			n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			return n, err == nil
		case bool:
			if value {
				return 1.0, true
			}
			return 0.0, true
		}
	}
	return nil, false
}

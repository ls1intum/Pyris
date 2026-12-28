package agent

// This file reads the arguments of a call. A model writes them, so nothing
// about them is certain.

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Arguments contains the values by the name of the parameter. For a tool, they
// have the declared types.
type Arguments map[string]any

// Text returns a string argument, or an empty string if it is missing.
func (a Arguments) Text(name string) string {
	text, _ := a[name].(string)
	return text
}

// Integer returns an integer argument, or 0 if it is missing.
func (a Arguments) Integer(name string) int {
	number, _ := a[name].(int)
	return number
}

// OptionalInteger returns an integer argument, or nil if it is missing.
func (a Arguments) OptionalInteger(name string) *int {
	if number, ok := a[name].(int); ok {
		return &number
	}
	return nil
}

// OptionalNumber returns a number, or nil if it is missing.
func (a Arguments) OptionalNumber(name string) *float64 {
	if number, ok := a[name].(float64); ok {
		return &number
	}
	return nil
}

// parseArguments reads the JSON object of a call. Its errors are sent to the
// model. Numbers stay as text until [coerceArgument], because an ID must not be
// rounded.
func parseArguments(text string) (Arguments, error) {
	arguments := Arguments{}
	if text == "" {
		return arguments, nil
	}
	decoded := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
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
		arguments[name] = argument
	}
	return arguments, nil
}

// coerceArgument converts a value to the JSON type of a parameter. It also
// accepts a number in a string and a boolean as 1 or 0, because models write
// them. The second result is false if the value does not fit.
func coerceArgument(value any, kind string) (any, bool) {
	switch kind {
	case "string":
		text, ok := value.(string)
		return text, ok
	case "integer":
		switch value := value.(type) {
		case json.Number:
			parsed, err := value.Int64()
			if err == nil {
				return int(parsed), true
			}
			decimal, err := value.Float64()
			integer := int(decimal)
			return integer, err == nil && float64(integer) == decimal
		case string:
			parsed, err := strconv.Atoi(strings.TrimSpace(value))
			return parsed, err == nil
		case bool:
			if value {
				return 1, true
			}
			return 0, true
		}
	case "number":
		switch value := value.(type) {
		case json.Number:
			parsed, err := value.Float64()
			return parsed, err == nil
		case string:
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			return parsed, err == nil
		case bool:
			if value {
				return 1.0, true
			}
			return 0.0, true
		}
	}
	return nil, false
}

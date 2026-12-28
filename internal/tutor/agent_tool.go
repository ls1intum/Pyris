package tutor

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type toolParameter struct {
	name     string
	kind     string
	optional bool
}

type tool struct {
	name        string
	description string
	parameters  []toolParameter
	invoke      func(context.Context, toolArguments) (any, error)
}

func (t tool) schema(strict bool) map[string]any {
	fields := make([]property, len(t.parameters))
	for i, parameter := range t.parameters {
		var schema any = map[string]any{"type": parameter.kind}
		if parameter.optional {
			schema = map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
		}
		fields[i] = property{parameter.name, schema}
	}
	function := map[string]any{"name": t.name, "description": t.description, "parameters": jsonObject(fields...)}
	if strict {
		function["strict"] = true
	}
	return map[string]any{"type": "function", "function": function}
}

func toolSchemas(tools []tool, strict bool) []map[string]any {
	schemas := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		schemas = append(schemas, t.schema(strict))
	}
	return schemas
}

func (t tool) bind(args toolArguments) (toolArguments, error) {
	bound := make(toolArguments, len(t.parameters))
	unknown := make([]string, 0, len(args))
	for name := range args {
		if !slices.ContainsFunc(t.parameters, func(p toolParameter) bool { return p.name == name }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) != 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown argument(s) for %s: %s", t.name, strings.Join(unknown, ", "))
	}
	for _, parameter := range t.parameters {
		value := args[parameter.name]
		if value == nil {
			if parameter.optional {
				continue
			}
			return nil, fmt.Errorf("missing required argument '%s' for %s", parameter.name, t.name)
		}
		converted, ok := coerceArgument(value, parameter.kind)
		if !ok {
			return nil, fmt.Errorf("invalid value for '%s' of %s: expected %s", parameter.name, t.name, parameter.kind)
		}
		bound[parameter.name] = converted
	}
	return bound, nil
}

func noArgTool(name, description string, fn func() any) tool {
	return tool{
		name: name, description: description,
		invoke: func(context.Context, toolArguments) (any, error) { return fn(), nil },
	}
}

package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

type Parameter struct {
	Name     string
	Kind     string
	Optional bool
}

type Tool struct {
	Name        string
	Description string
	Parameters  []Parameter
	Invoke      func(context.Context, Arguments) (any, error)
}

func (t Tool) schema(strict bool) map[string]any {
	fields := make([]modeltext.Property, len(t.Parameters))
	for i, parameter := range t.Parameters {
		var schema any = map[string]any{"type": parameter.Kind}
		if parameter.Optional {
			schema = map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
		}
		fields[i] = modeltext.Property{Name: parameter.Name, Schema: schema}
	}
	function := map[string]any{"name": t.Name, "description": t.Description, "parameters": modeltext.ObjectSchema(fields...)}
	if strict {
		function["strict"] = true
	}
	return map[string]any{"type": "function", "function": function}
}

func ToolSchemas(tools []Tool, strict bool) []map[string]any {
	schemas := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		schemas = append(schemas, t.schema(strict))
	}
	return schemas
}

func (t Tool) bind(args Arguments) (Arguments, error) {
	bound := make(Arguments, len(t.Parameters))
	unknown := make([]string, 0, len(args))
	for name := range args {
		if !slices.ContainsFunc(t.Parameters, func(p Parameter) bool { return p.Name == name }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) != 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown argument(s) for %s: %s", t.Name, strings.Join(unknown, ", "))
	}
	for _, parameter := range t.Parameters {
		value := args[parameter.Name]
		if value == nil {
			if parameter.Optional {
				continue
			}
			return nil, fmt.Errorf("missing required argument '%s' for %s", parameter.Name, t.Name)
		}
		converted, ok := coerceArgument(value, parameter.Kind)
		if !ok {
			return nil, fmt.Errorf("invalid value for '%s' of %s: expected %s", parameter.Name, t.Name, parameter.Kind)
		}
		bound[parameter.Name] = converted
	}
	return bound, nil
}

func ToolWithoutArguments(name, description string, fn func() any) Tool {
	return Tool{
		Name: name, Description: description,
		Invoke: func(context.Context, Arguments) (any, error) { return fn(), nil },
	}
}

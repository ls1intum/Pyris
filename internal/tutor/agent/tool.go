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
	Type     string
	Optional bool
}

type Tool struct {
	Name        string
	Description string
	Parameters  []Parameter
	Invoke      func(context.Context, Arguments) (any, error)
}

func (t Tool) schema(strict bool) map[string]any {
	properties := make([]modeltext.Property, len(t.Parameters))
	for i, parameter := range t.Parameters {
		var schema any = map[string]any{"type": parameter.Type}
		if parameter.Optional {
			schema = map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
		}
		properties[i] = modeltext.Property{Name: parameter.Name, Schema: schema}
	}
	function := map[string]any{"name": t.Name, "description": t.Description, "parameters": modeltext.ObjectSchema(properties...)}
	if strict {
		function["strict"] = true
	}
	return map[string]any{"type": "function", "function": function}
}

func ToolSchemas(tools []Tool, strict bool) []map[string]any {
	schemas := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		schemas = append(schemas, tool.schema(strict))
	}
	return schemas
}

func (t Tool) checkArguments(arguments Arguments) (Arguments, error) {
	checked := make(Arguments, len(t.Parameters))
	unknown := make([]string, 0, len(arguments))
	for name := range arguments {
		if !slices.ContainsFunc(t.Parameters, func(declared Parameter) bool { return declared.Name == name }) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) != 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("unknown argument(s) for %s: %s", t.Name, strings.Join(unknown, ", "))
	}
	for _, parameter := range t.Parameters {
		value := arguments[parameter.Name]
		if value == nil {
			if parameter.Optional {
				continue
			}
			return nil, fmt.Errorf("missing required argument '%s' for %s", parameter.Name, t.Name)
		}
		converted, ok := coerceArgument(value, parameter.Type)
		if !ok {
			return nil, fmt.Errorf("invalid value for '%s' of %s: expected %s", parameter.Name, t.Name, parameter.Type)
		}
		checked[parameter.Name] = converted
	}
	return checked, nil
}

func ToolWithoutArguments(name, description string, read func() any) Tool {
	return Tool{
		Name: name, Description: description,
		Invoke: func(context.Context, Arguments) (any, error) { return read(), nil },
	}
}

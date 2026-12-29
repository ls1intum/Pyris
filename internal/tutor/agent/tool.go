package agent

// This file describes tools to the model.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
)

// Parameter describes one argument that the model has to pass to a tool.
type Parameter struct {
	// Name is the name in the schema.
	Name string
	// Type is the JSON type: "string", "integer" or "number".
	Type string
	// Optional allows null.
	Optional bool
}

// Tool is a function that the model can call.
type Tool struct {
	// Name is unique among the tools of a request.
	Name string
	// Description tells the model when to use the tool. The texts are in
	// package prompts.
	Description string
	Parameters  []Parameter
	// Invoke runs the tool with checked arguments. A string is sent to the
	// model as it is, everything else as JSON. The model does not see the text
	// of an error.
	Invoke func(context.Context, Arguments) (any, error)
}

// schema returns the definition in the format of OpenAI. strict asks the
// provider to enforce it.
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

// ToolSchemas returns the definitions of tools for the field Tools of a request.
// strict asks the provider to accept only arguments that fit the definition.
func ToolSchemas(tools []Tool, strict bool) []map[string]any {
	schemas := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		schemas = append(schemas, tool.schema(strict))
	}
	return schemas
}

// checkArguments returns the arguments in their declared types. The error is
// written for the model, so that it can correct the call.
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

// ToolWithoutArguments returns a tool that only reads something that is already
// in the request.
func ToolWithoutArguments(name, description string, read func() any) Tool {
	return Tool{
		Name: name, Description: description,
		Invoke: func(context.Context, Arguments) (any, error) { return read(), nil },
	}
}

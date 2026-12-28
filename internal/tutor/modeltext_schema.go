package tutor

import "encoding/json"

// properties keeps the declared order in the request. A model that has to
// follow a schema writes its answer in that order, so the source of a citation
// label must come before the keyword.
type properties []property

type property struct {
	name   string
	schema any
}

func (p properties) MarshalJSON() ([]byte, error) {
	out := []byte{'{'}
	for i, field := range p {
		if i > 0 {
			out = append(out, ',')
		}
		name, err := json.Marshal(field.name)
		if err != nil {
			return nil, err
		}
		schema, err := json.Marshal(field.schema)
		if err != nil {
			return nil, err
		}
		out = append(append(append(out, name...), ':'), schema...)
	}
	return append(out, '}'), nil
}

// jsonObject requires every property, as strict schemas do.
func jsonObject(fields ...property) map[string]any {
	required := make([]string, len(fields))
	for i, field := range fields {
		required[i] = field.name
	}
	return map[string]any{
		"type": "object", "properties": properties(fields), "required": required, "additionalProperties": false,
	}
}

func jsonArray(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func schemaResponse(name, description string, schema map[string]any) map[string]any {
	schema["description"] = description
	return map[string]any{"type": "json_schema", "json_schema": map[string]any{
		"name": name, "strict": true, "schema": schema,
	}}
}

func plainString() map[string]any { return map[string]any{"type": "string"} }

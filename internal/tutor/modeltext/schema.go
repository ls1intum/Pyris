package modeltext

import "encoding/json"

// properties keeps the declared order in the request. A model that has to
// follow a schema writes its answer in that order, so the source of a citation
// label must come before the keyword.
type properties []Property

type Property struct {
	Name   string
	Schema any
}

func (p properties) MarshalJSON() ([]byte, error) {
	encoded := []byte{'{'}
	for i, field := range p {
		if i > 0 {
			encoded = append(encoded, ',')
		}
		name, err := json.Marshal(field.Name)
		if err != nil {
			return nil, err
		}
		schema, err := json.Marshal(field.Schema)
		if err != nil {
			return nil, err
		}
		encoded = append(append(append(encoded, name...), ':'), schema...)
	}
	return append(encoded, '}'), nil
}

// jsonObject requires every property, as strict schemas do.
func ObjectSchema(fieldsInOrder ...Property) map[string]any {
	required := make([]string, len(fieldsInOrder))
	for i, field := range fieldsInOrder {
		required[i] = field.Name
	}
	return map[string]any{
		"type": "object", "properties": properties(fieldsInOrder), "required": required, "additionalProperties": false,
	}
}

func ArraySchema(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func ResponseFormat(name, description string, schema map[string]any) map[string]any {
	schema["description"] = description
	return map[string]any{"type": "json_schema", "json_schema": map[string]any{
		"name": name, "strict": true, "schema": schema,
	}}
}

func StringSchema() map[string]any { return map[string]any{"type": "string"} }

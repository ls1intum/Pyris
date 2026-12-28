package modeltext

// This file describes JSON to a model as a JSON Schema.

import "encoding/json"

// properties keeps the declared order in the request. A model that has to
// follow a schema writes its answer in this order. The order matters: for a
// citation, the model has to name the source before it writes the label for it.
type properties []Property

// Property is one field that the model has to write into an object, see
// [ObjectSchema].
type Property struct {
	// Name is the key in the JSON of the model.
	Name string
	// Schema describes the value, for example [StringSchema]. It can be any
	// value that can be encoded as JSON.
	Schema any
}

// MarshalJSON writes an object. A map would sort the names.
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

// ObjectSchema returns the schema of an object. All properties are required and
// no others are allowed, as strict schemas demand. An optional property has to
// allow null.
func ObjectSchema(fieldsInOrder ...Property) map[string]any {
	required := make([]string, len(fieldsInOrder))
	for i, field := range fieldsInOrder {
		required[i] = field.Name
	}
	return map[string]any{
		"type": "object", "properties": properties(fieldsInOrder), "required": required, "additionalProperties": false,
	}
}

// ArraySchema returns the schema of an array whose entries all follow items.
func ArraySchema(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

// ResponseFormat returns the value for the field ResponseFormat of a request in
// package llm. The description becomes part of schema.
func ResponseFormat(name, description string, schema map[string]any) map[string]any {
	schema["description"] = description
	return map[string]any{"type": "json_schema", "json_schema": map[string]any{
		"name": name, "strict": true, "schema": schema,
	}}
}

// StringSchema returns the schema of a string.
func StringSchema() map[string]any { return map[string]any{"type": "string"} }

package api

// This file reads the OpenAPI document and prepares it for validation.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ls1intum/Pyris/api"
)

// schemaPrefix is how a reference to a named schema begins.
const schemaPrefix = "#/components/schemas/"

// requestSchemas parses the OpenAPI document and compiles a validator for every
// request body. It does the work once, at the first call. Later calls return
// the same result, also the same error.
//
// An ingestion job is the body of no route, because the worker fetches it from
// Artemis. It is therefore listed by hand.
var requestSchemas = sync.OnceValues(func() (definitions, error) {
	var doc struct {
		Components struct{ Schemas definitions }
		Paths      map[string]struct {
			Post struct {
				RequestBody struct {
					Content map[string]struct{ Schema schemaNode }
				}
			}
		}
	}
	if err := json.Unmarshal(contract.OpenAPI, &doc); err != nil {
		return nil, err
	}
	raw, err := jsonschema.UnmarshalJSON(bytes.NewReader(contract.OpenAPI))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	const base = "urn:pyris:api"
	if err := compiler.AddResource(base, raw); err != nil {
		return nil, err
	}
	schemas := doc.Components.Schemas
	bodies := []string{"IngestionPipelineExecutionDto"}
	for _, op := range doc.Paths {
		content := op.Post.RequestBody.Content["application/json"]
		if content.Schema.Ref != "" {
			bodies = append(bodies, strings.TrimPrefix(content.Schema.Ref, schemaPrefix))
		}
	}
	// Text content has no required fields, so anyOf alone accepts even
	// malformed images, tool responses and structured messages as text.
	text := schemas["TextMessageContentDTO"]
	if text == nil {
		return nil, errors.New("missing request schema TextMessageContentDTO")
	}
	structured := []string{"ImageMessageContentDTO", "JsonMessageContentDTO", "ToolMessageContentDTO"}
	for _, name := range append(bodies, structured...) {
		if schemas[name] == nil {
			return nil, fmt.Errorf("missing request schema %s", name)
		}
		v, err := compiler.Compile(base + schemaPrefix + name)
		if err != nil {
			return nil, err
		}
		schemas[name].validator = v
		if slices.Contains(structured, name) {
			schemas[name].textFallback = text
		}
	}
	return schemas, nil
})

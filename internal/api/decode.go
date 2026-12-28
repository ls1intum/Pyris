package api

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// Prepare compiles all request validators before accepting work. A broken
// specification should fail startup, never reject every valid user request.
func CompileSchemas() error {
	_, err := requestSchemas()
	return err
}

// Decode validates HTTP requests and worker claims against the same contract.
func Decode[T any](reader io.Reader) (T, error) {
	var decoded T
	schemas, err := requestSchemas()
	if err != nil {
		return decoded, errors.New("invalid request schema")
	}
	schema := schemas[reflect.TypeFor[T]().Name()]
	if schema == nil || schema.validator == nil {
		return decoded, errors.New("unknown request schema")
	}
	decoder := jsontext.NewDecoder(reader, jsontext.AllowDuplicateNames(true))
	var input any
	if err := jsonv2.UnmarshalDecode(decoder, &input, preserveNumbers); errors.Is(err, io.EOF) {
		return decoded, errors.New("body: Field required (missing)")
	} else if err != nil {
		return decoded, errors.New("body: JSON decode error (json_invalid)")
	}
	if _, err := decoder.ReadToken(); err != io.EOF {
		return decoded, errors.New("body: JSON decode error (json_invalid)")
	}
	input = schemas.normalize(schema, input)
	if err := schema.validator.Validate(input); err != nil {
		return decoded, validationError(err)
	}
	// A claim can carry an entire deck. It has already passed validation.
	// Keep that string when binding the DTO instead of copying it through
	// a second JSON encoding, escaped string buffer and decode.
	if claim, ok := any(&decoded).(*IngestionPipelineExecutionDto); ok {
		claimFields, _ := input.(map[string]any)
		unit, _ := claimFields["pyrisLectureUnit"].(map[string]any)
		if pdf, present := unit["pdfFile"].(string); present {
			claim.PyrisLectureUnit.PdfFile = &pdf
			delete(unit, "pdfFile")
		}
	}
	encoded, err := json.Marshal(input)
	if err != nil || json.Unmarshal(encoded, &decoded) != nil {
		return decoded, errors.New("body: Invalid value (value_error)")
	}
	return decoded, nil
}

// Do not use the validator's formatted error: it can include the complete
// input, including a callback token. Keep even unknown dictionary keys out.
func validationError(err error) error {
	var root *jsonschema.ValidationError
	if !errors.As(err, &root) {
		return errors.New("body: Invalid value (value_error)")
	}
	var messages []string
	var collect func(*jsonschema.ValidationError)
	collect = func(failure *jsonschema.ValidationError) {
		if len(failure.Causes) > 0 {
			for _, cause := range failure.Causes {
				collect(cause)
			}
			return
		}
		path := "body"
		for _, field := range failure.InstanceLocation {
			if _, err := strconv.Atoi(field); err != nil && !isKnownField(field) {
				break
			}
			path += "." + field
		}
		switch detail := failure.ErrorKind.(type) {
		case *kind.Required:
			for _, name := range detail.Missing {
				messages = append(messages, path+"."+name+": Field required (missing)")
			}
		case *kind.MinLength:
			messages = append(messages, fmt.Sprintf("%s: String should have at least %d character(s) (string_too_short)", path, detail.Want))
		case *kind.Minimum:
			messages = append(messages, path+": Input should be greater than or equal to "+detail.Want.FloatString(0)+" (greater_than_equal)")
		case *kind.Maximum:
			messages = append(messages, path+": Input should be less than or equal to "+detail.Want.FloatString(0)+" (less_than_equal)")
		case *kind.Pattern:
			messages = append(messages, path+": Value error, query must not be blank (value_error)")
		case *kind.Format:
			messages = append(messages, path+": Input should be a valid datetime (datetime_parsing)")
		case *kind.Enum:
			messages = append(messages, path+": Invalid choice (enum)")
		default:
			messages = append(messages, path+": Invalid value (value_error)")
		}
	}
	collect(root)
	return errors.New(strings.Join(slices.Compact(messages), "; "))
}

// Package api contains the generated Pyris server interface and wire types.
package api

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config generate.yml -o api.gen.go ../../api/openapi.json

// Value returns the value of an optional property, or the zero value if absent.
func Value[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

func Ptr[T any](v T) *T { return &v }

// Credential is write-only. Accidentally logging a DTO, or serializing it
// for a prompt or trace, must never reveal the run's callback credential.
type Credential string

func (Credential) String() string               { return "[redacted]" }
func (Credential) GoString() string             { return "[redacted]" }
func (Credential) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

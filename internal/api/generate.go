package api

// This file holds the command that generates api.gen.go. It is separate,
// because a generated file cannot carry its own command.

//go:generate go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config generate.yml -o api.gen.go ../../api/openapi.json

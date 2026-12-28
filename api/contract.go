package contract

// This file embeds the OpenAPI document.

import _ "embed"

// OpenAPI is the content of openapi.json. Callers must not change it.
//
//go:embed openapi.json
var OpenAPI []byte

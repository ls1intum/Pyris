// Package contract embeds the same OpenAPI document used to generate both ends of the Pyris API.
package contract

import _ "embed"

//go:embed openapi.json
var OpenAPI []byte

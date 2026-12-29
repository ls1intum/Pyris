package api

// This file contains the type for the secret that authenticates callbacks.

// Credential is the token that Pyris sends back to Artemis with every callback
// of a run. Whoever has it can write into the chat of that run.
//
// Requests are logged, traced and copied into prompts at many places. The
// methods of this type make all usual ways to print a value return a
// placeholder, so that a request can be logged without a leak. Convert it with
// string(credential) where the real token is needed. Reading a credential from
// JSON works as usual.
type Credential string

// String returns a placeholder for %s, %v and all functions that print text.
func (Credential) String() string { return "[redacted]" }

// GoString returns a placeholder for %#v.
func (Credential) GoString() string { return "[redacted]" }

// MarshalJSON writes a placeholder. A request that is encoded again therefore
// has no usable token.
func (Credential) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

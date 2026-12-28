package api

// Credential is write-only. Accidentally logging a DTO, or serializing it
// for a prompt or trace, must never reveal the run's callback credential.
type Credential string

func (Credential) String() string { return "[redacted]" }

func (Credential) GoString() string { return "[redacted]" }

func (Credential) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

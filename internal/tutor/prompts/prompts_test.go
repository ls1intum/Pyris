package prompts

// This file tests the filled templates.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// TestPromptParity compares the checksums of filled templates with those of the
// Python service. If you change a prompt on purpose, update
// testdata/prompt-parity.json.
func TestPromptParity(t *testing.T) {
	// Captured from Python 8bc9473, using the original Jinja environment or
	// str.format with the same arguments. SHA-256 covers the entire prompt,
	// including whitespace in the system prompt cache prefix.
	var cases []struct {
		Name     string
		Template string
		Data     Data
		SHA256   string
	}
	data, err := os.ReadFile("testdata/prompt-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Template+"/"+tc.Name, func(t *testing.T) {
			prompt := Render(tc.Template, tc.Data)
			digest := sha256.Sum256([]byte(prompt))
			if actual := hex.EncodeToString(digest[:]); actual != tc.SHA256 {
				t.Errorf("rendered prompt hash %q, want %q", actual, tc.SHA256)
			}
		})
	}
}

package tutor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

func TestPromptParity(t *testing.T) {
	// Captured from Python 8bc9473, using the original Jinja environment or
	// str.format with the same arguments. SHA-256 covers the entire prompt,
	// including whitespace in the system prompt cache prefix.
	var cases []struct {
		Name     string
		Template string
		Data     promptData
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
			prompt := renderPrompt(tc.Template, tc.Data)
			digest := sha256.Sum256([]byte(prompt))
			if actual := hex.EncodeToString(digest[:]); actual != tc.SHA256 {
				t.Errorf("rendered prompt hash %q, want %q", actual, tc.SHA256)
			}
		})
	}
}

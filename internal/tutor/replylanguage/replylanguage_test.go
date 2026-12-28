package replylanguage

// This file tests the decisions.

import (
	"encoding/json"
	"os"
	"testing"
)

// TestReplyLanguageParity compares the results with those of the Python
// service.
func TestReplyLanguageParity(t *testing.T) {
	// Results captured from iris.common.reply_language on Python 8bc9473.
	var cases struct {
		Detect []struct {
			Text     string
			Language string
		}
		Reply []struct {
			Answer     string
			LatestUser string
			History    []Turn
			Setting    string
			Language   string
			Previous   string
		}
	}
	data, err := os.ReadFile("testdata/language-parity.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases.Detect {
		if got := detectName(tc.Text); got != tc.Language {
			t.Errorf("detectLanguageName(%q) = %q, want %q", tc.Text, got, tc.Language)
		}
	}
	for i, tc := range cases.Reply {
		if got := Of(tc.Answer, tc.LatestUser, tc.History, tc.Setting); got != tc.Language {
			t.Errorf("reply-language case %d: got %q, want %q", i, got, tc.Language)
		}
		if got := Previous(tc.History, tc.Setting); got != tc.Previous {
			t.Errorf("previous-reply-language case %d: got %q, want %q", i, got, tc.Previous)
		}
	}
}

package search

// This file passes the draft of an answer to Artemis.

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/search/answer"
)

// answerStream holds back the beginning of an answer until it is clear that it
// is not [answer.NoAnswer]. A user must not see this word.
type answerStream struct {
	reporter callback.Reporter
	// buffer contains the text that was held back.
	buffer string
	// started is true once text was passed on.
	started bool
	// refused is true if the model has no answer. Everything that follows is
	// dropped.
	refused bool
}

// appendText takes the next part from the model.
func (s *answerStream) appendText(delta string) {
	if s.refused {
		return
	}
	if s.started {
		s.reporter.AppendDraft(delta, nil)
		return
	}
	s.buffer += delta
	text := strings.ToLower(strings.TrimSpace(s.buffer))
	if strings.HasPrefix(text, answer.NoAnswer) {
		s.refused = true
		s.buffer = ""
		return
	}
	if strings.HasPrefix(answer.NoAnswer, text) {
		return
	}
	s.reporter.AppendDraft(s.buffer, nil)
	s.buffer = ""
	s.started = true
}

// reset removes the draft at the user and starts again, for example when the
// request is repeated.
func (s *answerStream) reset() {
	if s.started {
		s.reporter.ResetDraft()
	}
	s.buffer = ""
	s.started = false
	s.refused = false
}

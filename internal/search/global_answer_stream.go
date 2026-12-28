package search

import (
	"strings"

	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/search/answer"
)

type answerStream struct {
	reporter callback.Reporter
	buffer   string
	started  bool
	refused  bool
}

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

func (s *answerStream) reset() {
	if s.started {
		s.reporter.ResetDraft()
	}
	s.buffer = ""
	s.started = false
	s.refused = false
}

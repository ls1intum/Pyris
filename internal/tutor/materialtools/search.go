package materialtools

// This file searches lectures and FAQs.

import (
	"context"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// SearchTools offers the searches to a model and remembers the results during
// one answer.
type SearchTools struct {
	Run *agent.Run
	// Scope returns where to search. It is a function because the chat can
	// change to another lecture during an answer.
	Scope func() material.Scope
	// Citations gives every result a source ID. It is nil for pipelines without
	// citations.
	Citations *citation.Registry
	// Found contains the results of all searches in the present scope.
	Found material.LectureContent
	// searchCount is the number of successful searches for lectures.
	searchCount int
	// HasLectures is true if the course has lectures. The caller sets it and
	// offers the search only then.
	HasLectures bool
	// HasFAQs is the same for FAQs.
	HasFAQs bool
	// Language is the English name of the language of the lectures, or empty. A
	// query in this language finds more.
	Language string
}

// CheckAvailability asks at the same time whether a course has lectures and
// FAQs.
func CheckAvailability(ctx context.Context, run *agent.Run, scope material.Scope) (hasLectures, hasFAQs bool) {
	var queries guard.WaitGroup
	queries.Go(ctx, func() { hasLectures = run.Clients.Retrieval.HasLectures(ctx, scope) })
	queries.Go(ctx, func() { hasFAQs = run.Clients.Retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return hasLectures, hasFAQs
}

// Reset forgets the results. Call it when the scope changes.
func (s *SearchTools) Reset() {
	s.searchCount = 0
	s.Found = material.LectureContent{}
}

// LectureSearch returns the tool for lectures. The model can use it three
// times, because every search needs several calls to models and makes the
// student wait.
func (s *SearchTools) LectureSearch() agent.Tool {
	const name = "lecture_content_retrieval"
	language := "in the language of the course material"
	if s.Language != "" {
		language = "in " + s.Language + ", the language of the course material"
	}
	const limit = 3
	description := strings.NewReplacer("{language}", language, "{limit}", strconv.Itoa(limit)).Replace(prompts.ToolDescription(name))
	return agent.Tool{
		Name: name, Description: description, Parameters: []agent.Parameter{{Name: "query", Type: "string"}},
		Invoke: func(ctx context.Context, arguments agent.Arguments) (any, error) {
			query := arguments.Text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the concept or question you need from the lecture material.", nil
			}
			if s.searchCount >= limit {
				return "You already searched 3 times for this lecture. Answer with the material you have, and say what it does not cover.", nil
			}
			content, err := s.Run.Clients.Retrieval.RetrieveLecture(ctx, s.Scope(), query, s.Run.IsLocal())
			if err != nil {
				return nil, err
			}
			s.Found = material.MergeLectureContent(s.Found, content)
			s.searchCount++
			return citation.FormatLectureContent(content, s.Citations), nil
		},
	}
}

// FAQSearch returns the tool with which the model searches the FAQs of the
// course. In contrast to [SearchTools.LectureSearch], the number of searches is
// not limited here.
func (s *SearchTools) FAQSearch() agent.Tool {
	const name = "faq_content_retrieval"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{{Name: "query", Type: "string"}},
		Invoke: func(ctx context.Context, arguments agent.Arguments) (any, error) {
			query := arguments.Text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the question you need answered from the course FAQ.", nil
			}
			faqs, err := s.Run.Clients.Retrieval.RetrieveFAQs(ctx, s.Scope(), query, 10, 0.9, s.Run.IsLocal())
			if err != nil {
				return nil, err
			}
			return citation.FormatFAQs(faqs, s.Citations), nil
		},
	}
}

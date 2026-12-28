package materialtools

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

type SearchTools struct {
	Run         *agent.Run
	Scope       func() material.Scope
	Citations   *citation.Registry
	Found       material.LectureContent
	searchCount int
	HasLectures bool
	HasFAQs     bool
	Language    string
}

func CheckAvailability(ctx context.Context, run *agent.Run, scope material.Scope) (hasLectures, hasFAQs bool) {
	var queries guard.WaitGroup
	queries.Go(ctx, func() { hasLectures = run.Clients.Retrieval.HasLectures(ctx, scope) })
	queries.Go(ctx, func() { hasFAQs = run.Clients.Retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return hasLectures, hasFAQs
}

func (s *SearchTools) Reset() {
	s.searchCount = 0
	s.Found = material.LectureContent{}
}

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

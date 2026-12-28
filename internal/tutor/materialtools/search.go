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
	searches    int
	HasLectures bool
	HasFAQs     bool
	Language    string
}

func Available(ctx context.Context, r *agent.Run, scope material.Scope) (lectures, faqs bool) {
	var queries guard.WaitGroup
	queries.Go(ctx, func() { lectures = r.Clients.Retrieval.HasLectures(ctx, scope) })
	queries.Go(ctx, func() { faqs = r.Clients.Retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return lectures, faqs
}

func (m *SearchTools) Reset() {
	m.searches = 0
	m.Found = material.LectureContent{}
}

func (m *SearchTools) LectureSearch() agent.Tool {
	const name = "lecture_content_retrieval"
	language := "in the language of the course material"
	if m.Language != "" {
		language = "in " + m.Language + ", the language of the course material"
	}
	const limit = 3
	description := strings.NewReplacer("{language}", language, "{limit}", strconv.Itoa(limit)).Replace(prompts.ToolDescription(name))
	return agent.Tool{
		Name: name, Description: description, Parameters: []agent.Parameter{{Name: "query", Kind: "string"}},
		Invoke: func(ctx context.Context, args agent.Arguments) (any, error) {
			query := args.Text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the concept or question you need from the lecture material.", nil
			}
			if m.searches >= limit {
				return "You already searched 3 times for this lecture. Answer with the material you have, and say what it does not cover.", nil
			}
			content, err := m.Run.Clients.Retrieval.RetrieveLecture(ctx, m.Scope(), query, m.Run.Local())
			if err != nil {
				return nil, err
			}
			m.Found = material.MergeLectureContent(m.Found, content)
			m.searches++
			return citation.FormatLectureContent(content, m.Citations), nil
		},
	}
}

func (m *SearchTools) FAQSearch() agent.Tool {
	const name = "faq_content_retrieval"
	return agent.Tool{
		Name: name, Description: prompts.ToolDescription(name), Parameters: []agent.Parameter{{Name: "query", Kind: "string"}},
		Invoke: func(ctx context.Context, args agent.Arguments) (any, error) {
			query := args.Text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the question you need answered from the course FAQ.", nil
			}
			faqs, err := m.Run.Clients.Retrieval.RetrieveFAQs(ctx, m.Scope(), query, 10, 0.9, m.Run.Local())
			if err != nil {
				return nil, err
			}
			return citation.FormatFAQs(faqs, m.Citations), nil
		},
	}
}

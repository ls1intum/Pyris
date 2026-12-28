package tutor

import (
	"context"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type materialTools struct {
	run          *run
	scope        func() material.Scope
	citations    *citation.Registry
	content      material.LectureContent
	searches     int
	allowLecture bool
	allowFAQ     bool
	language     string
}

func (r *run) materialAvailability(ctx context.Context, scope material.Scope) (lectures, faqs bool) {
	var queries guard.WaitGroup
	queries.Go(ctx, func() { lectures = r.svc.retrieval.HasLectures(ctx, scope) })
	queries.Go(ctx, func() { faqs = r.svc.retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return lectures, faqs
}

func (m *materialTools) clear() {
	m.searches = 0
	m.content = material.LectureContent{}
}

func (m *materialTools) lectureTool() tool {
	const name = "lecture_content_retrieval"
	language := "in the language of the course material"
	if m.language != "" {
		language = "in " + m.language + ", the language of the course material"
	}
	const limit = 3
	description := strings.NewReplacer("{language}", language, "{limit}", strconv.Itoa(limit)).Replace(describeTool(name))
	return tool{
		name: name, description: description, parameters: []toolParameter{{name: "query", kind: "string"}},
		invoke: func(ctx context.Context, args toolArguments) (any, error) {
			query := args.text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the concept or question you need from the lecture material.", nil
			}
			if m.searches >= limit {
				return "You already searched 3 times for this lecture. Answer with the material you have, and say what it does not cover.", nil
			}
			content, err := m.run.svc.retrieval.RetrieveLecture(ctx, m.scope(), query, m.run.local())
			if err != nil {
				return nil, err
			}
			m.content = material.MergeLectureContent(m.content, content)
			m.searches++
			return citation.FormatLectureContent(content, m.citations), nil
		},
	}
}

func (m *materialTools) faqTool() tool {
	const name = "faq_content_retrieval"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "query", kind: "string"}},
		invoke: func(ctx context.Context, args toolArguments) (any, error) {
			query := args.text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the question you need answered from the course FAQ.", nil
			}
			faqs, err := m.run.svc.retrieval.RetrieveFAQs(ctx, m.scope(), query, 10, 0.9, m.run.local())
			if err != nil {
				return nil, err
			}
			return citation.FormatFAQs(faqs, m.citations), nil
		},
	}
}

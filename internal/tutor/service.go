// Package tutor implements Iris chat and teaching pipelines.
package tutor

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

type modelClient interface {
	Resolve(llm.Role) (llm.Model, error)
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
}

type courseRetrieval interface {
	MCQMaterial(context.Context, search.Scope) (string, error)
	RetrieveLecture(context.Context, search.Scope, string, bool) (search.LectureContent, error)
	ContextContent(context.Context, search.Scope, []search.ContextPage, []search.ContextTimestamp) (search.LectureContent, error)
	CourseMaterialLanguage(context.Context, search.Scope) (string, error)
	HasLectures(context.Context, search.Scope) bool
	HasFAQs(context.Context, search.Scope) bool
	RetrieveFAQs(context.Context, search.Scope, string, int, float64, bool) ([]search.FAQ, error)
}

// Service holds the shared clients. A run owns its own history, tools and usage.
type Service struct {
	models    modelClient
	retrieval courseRetrieval
}

func New(_ *config.Config, models *llm.Client, retrieval *search.Service) *Service {
	return &Service{models: models, retrieval: retrieval}
}

type run struct {
	svc      *Service
	reporter callback.Reporter
	settings api.PipelineExecutionSettingsDTO
	usage    []llm.Usage
}

func (r *run) local() bool { return api.Value(r.settings.Selection) == "LOCAL_AI" }

func (r *run) variant() string {
	if variant := api.Value(r.settings.Variant); variant != "" {
		return variant
	}
	return "default"
}

func (r *run) role(pipeline, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: r.variant(), Name: name, Local: r.local()}
}

func (r *run) sideRole(pipeline, variant, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: variant, Name: name, Local: r.local()}
}

func (r *run) scope(courseID int) search.Scope {
	return search.Scope{BaseURL: r.settings.ArtemisBaseUrl, CourseID: courseID}
}

func (r *run) chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResult, error) {
	result, err := r.svc.models.Chat(ctx, req)
	r.usage = append(r.usage, result.Usage...)
	return result, err
}

func (r *run) complete(fields callback.Fields) callback.Fields {
	if fields == nil {
		fields = callback.Fields{}
	}
	if len(r.usage) != 0 {
		fields["tokens"] = append([]llm.Usage(nil), r.usage...)
	}
	return fields
}

func (r *run) failed(ctx context.Context, message string, err error) (callback.Fields, error) {
	if ctx.Err() != nil {
		return r.complete(nil), ctx.Err()
	}
	return r.complete(nil), callback.Failure("", message, err)
}

func textMessage(role, text string) llm.Message {
	return llm.Message{"role": role, "content": text}
}

func jsonText(value any) string {
	var result bytes.Buffer
	encoder := json.NewEncoder(&result)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(result.String(), "\n")
}

func clipRunes(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}

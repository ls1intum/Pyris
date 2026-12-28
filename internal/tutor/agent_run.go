package tutor

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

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

func (r *run) scope(courseID int) material.Scope {
	return material.Scope{BaseURL: r.settings.ArtemisBaseUrl, CourseID: courseID}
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

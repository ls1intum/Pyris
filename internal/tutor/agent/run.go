package agent

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type Run struct {
	Clients  *Clients
	Reporter callback.Reporter
	Settings api.PipelineExecutionSettingsDTO
	Usage    []llm.Usage
}

func (r *Run) IsLocal() bool { return api.Value(r.Settings.Selection) == "LOCAL_AI" }

func (r *Run) Variant() string {
	if variant := api.Value(r.Settings.Variant); variant != "" {
		return variant
	}
	return "default"
}

func (r *Run) Role(pipeline, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: r.Variant(), Name: name, Local: r.IsLocal()}
}

func (r *Run) VariantRole(pipeline, variant, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: variant, Name: name, Local: r.IsLocal()}
}

func (r *Run) CourseScope(courseID int) material.Scope {
	return material.Scope{BaseURL: r.Settings.ArtemisBaseUrl, CourseID: courseID}
}

func (r *Run) Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	result, err := r.Clients.Models.Chat(ctx, request)
	r.Usage = append(r.Usage, result.Usage...)
	return result, err
}

func (r *Run) WithUsage(fields callback.Fields) callback.Fields {
	if fields == nil {
		fields = callback.Fields{}
	}
	if len(r.Usage) != 0 {
		fields["tokens"] = append([]llm.Usage(nil), r.Usage...)
	}
	return fields
}

func (r *Run) Failed(ctx context.Context, message string, err error) (callback.Fields, error) {
	if ctx.Err() != nil {
		return r.WithUsage(nil), ctx.Err()
	}
	return r.WithUsage(nil), callback.Failure("", message, err)
}

package agent

// This file contains what belongs to one request.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
)

// Run is the state of one pipeline run. It is used by one goroutine. Work that
// runs at the same time collects its usage separately and adds it at the end.
type Run struct {
	// Clients are shared with all other runs.
	Clients  *Clients
	Reporter callback.Reporter
	// Settings are from the request and contain the installation, the variant
	// and the choice between local and cloud models.
	Settings api.PipelineExecutionSettingsDTO
	// Usage contains all paid calls so far, including failed ones.
	Usage []llm.Usage
}

// IsLocal reports whether the user allows only local models.
func (r *Run) IsLocal() bool { return api.Value(r.Settings.Selection) == "LOCAL_AI" }

// Variant returns the variant of the request, or "default".
func (r *Run) Variant() string {
	if variant := api.Value(r.Settings.Variant); variant != "" {
		return variant
	}
	return "default"
}

// Role returns a role of a pipeline in the variant of the request.
func (r *Run) Role(pipeline, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: r.Variant(), Name: name, Local: r.IsLocal()}
}

// VariantRole returns a role in a fixed variant. Small tasks around an answer
// use the same model in all variants.
func (r *Run) VariantRole(pipeline, variant, name string) llm.Role {
	return llm.Role{Pipeline: pipeline, Variant: variant, Name: name, Local: r.IsLocal()}
}

// CourseScope returns the scope for a search in a course of the installation.
func (r *Run) CourseScope(courseID int) material.Scope {
	return material.Scope{BaseURL: r.Settings.ArtemisBaseUrl, CourseID: courseID}
}

// Chat asks a model and records the usage. Do not call it from several
// goroutines.
func (r *Run) Chat(ctx context.Context, request llm.ChatRequest) (llm.ChatResult, error) {
	result, err := r.Clients.Models.Chat(ctx, request)
	r.Usage = append(r.Usage, result.Usage...)
	return result, err
}

// WithUsage adds the usage to the fields of a callback and returns them. fields
// can be nil.
func (r *Run) WithUsage(fields callback.Fields) callback.Fields {
	if fields == nil {
		fields = callback.Fields{}
	}
	if len(r.Usage) != 0 {
		fields["tokens"] = append([]llm.Usage(nil), r.Usage...)
	}
	return fields
}

// Failed returns the results of a pipeline that has failed: the usage and an
// error with a message for the user. If the context has ended, it returns the
// error of the context instead.
func (r *Run) Failed(ctx context.Context, message string, err error) (callback.Fields, error) {
	if ctx.Err() != nil {
		return r.WithUsage(nil), ctx.Err()
	}
	return r.WithUsage(nil), callback.Failure("", message, err)
}

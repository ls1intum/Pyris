package tutor

// This file connects the requests with their pipelines.

import (
	"context"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/authoring"
	"github.com/ls1intum/Pyris/internal/tutor/chat"
	"github.com/ls1intum/Pyris/internal/tutor/discussion"
	"github.com/ls1intum/Pyris/internal/tutor/struggle"
)

// Service contains all pipelines. One service is used by all requests at the
// same time.
type Service struct {
	clients agent.Clients
}

// New returns a service that uses the given models and searches.
func New(models agent.ModelClient, retrieval agent.CourseRetrieval) *Service {
	return &Service{clients: agent.Clients{Models: models, Retrieval: retrieval}}
}

// AnswerChat is [chat.Service.Answer].
func (s *Service) AnswerChat(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error) {
	return (*chat.Service)(&s.clients).Answer(ctx, request, event, reporter)
}

// SuggestReply is [discussion.Service.SuggestReply].
func (s *Service) SuggestReply(ctx context.Context, request api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).SuggestReply(ctx, request, reporter)
}

// AnswerPost is [discussion.Service.AnswerPost].
func (s *Service) AnswerPost(ctx context.Context, request api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).AnswerPost(ctx, request, reporter)
}

// Intervene is [struggle.Service.Intervene].
func (s *Service) Intervene(ctx context.Context, request api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*struggle.Service)(&s.clients).Intervene(ctx, request, reporter)
}

// Rewrite is [authoring.Service.Rewrite].
func (s *Service) Rewrite(ctx context.Context, request api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).Rewrite(ctx, request, reporter)
}

// ExtractCompetencies is [authoring.Service.ExtractCompetencies].
func (s *Service) ExtractCompetencies(ctx context.Context, request api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).ExtractCompetencies(ctx, request, reporter)
}

// FindInconsistencies is [authoring.Service.FindInconsistencies].
func (s *Service) FindInconsistencies(ctx context.Context, request api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).FindInconsistencies(ctx, request, reporter)
}

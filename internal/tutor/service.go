// Package tutor implements Iris chat and teaching pipelines.
package tutor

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

type Service struct {
	clients agent.Clients
}

func New(models agent.ModelClient, retrieval agent.CourseRetrieval) *Service {
	return &Service{clients: agent.Clients{Models: models, Retrieval: retrieval}}
}

func (s *Service) Chat(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error) {
	return (*chat.Service)(&s.clients).Answer(ctx, dto, event, reporter)
}

func (s *Service) Suggest(ctx context.Context, dto api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).SuggestReply(ctx, dto, reporter)
}

func (s *Service) Autonomous(ctx context.Context, dto api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).AnswerPost(ctx, dto, reporter)
}

func (s *Service) Struggle(ctx context.Context, dto api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*struggle.Service)(&s.clients).Intervene(ctx, dto, reporter)
}

func (s *Service) Rewrite(ctx context.Context, dto api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).Rewrite(ctx, dto, reporter)
}

func (s *Service) Competencies(ctx context.Context, dto api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).ExtractCompetencies(ctx, dto, reporter)
}

func (s *Service) Inconsistency(ctx context.Context, dto api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).FindInconsistencies(ctx, dto, reporter)
}

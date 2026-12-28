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
//
// internal/server calls one method for each run that Artemis starts, in a
// goroutine of the run. A method returns when the run is complete. Its progress
// and early results go to reporter. The returned fields and the error belong
// into the last callback, which the caller sends. The fields contain the usage
// of the models, also with an error.
type Service struct {
	clients agent.Clients
}

// New returns a service that uses the given models and searches.
func New(models agent.ModelClient, retrieval agent.CourseRetrieval) *Service {
	return &Service{clients: agent.Clients{Models: models, Retrieval: retrieval}}
}

// AnswerChat answers the last message of a chat. event is empty, or names what
// happened in Artemis if Iris starts the conversation itself. The answer already
// goes to reporter. The returned fields contain what follows after it, for
// example the title. See [chat.Service.Answer].
func (s *Service) AnswerChat(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error) {
	return (*chat.Service)(&s.clients).Answer(ctx, request, event, reporter)
}

// SuggestReply proposes to a tutor how to reply to a post, or answers a question
// of the tutor about it. See [discussion.Service.SuggestReply].
func (s *Service) SuggestReply(ctx context.Context, request api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).SuggestReply(ctx, request, reporter)
}

// AnswerPost answers a post without a tutor and says how certain the answer is.
// Artemis decides with this number what happens to it. See
// [discussion.Service.AnswerPost].
func (s *Service) AnswerPost(ctx context.Context, request api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*discussion.Service)(&s.clients).AnswerPost(ctx, request, reporter)
}

// Intervene decides whether a student who struggles with an exercise gets help,
// and writes the hint. See [struggle.Service.Intervene].
func (s *Service) Intervene(ctx context.Context, request api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*struggle.Service)(&s.clients).Intervene(ctx, request, reporter)
}

// Rewrite improves the text of an FAQ or a problem statement for an instructor.
// See [authoring.Service.Rewrite].
func (s *Service) Rewrite(ctx context.Context, request api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).Rewrite(ctx, request, reporter)
}

// ExtractCompetencies proposes competencies for the description of a course. See
// [authoring.Service.ExtractCompetencies].
func (s *Service) ExtractCompetencies(ctx context.Context, request api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).ExtractCompetencies(ctx, request, reporter)
}

// FindInconsistencies looks for contradictions between a problem statement, the
// template and the solution. See [authoring.Service.FindInconsistencies].
func (s *Service) FindInconsistencies(ctx context.Context, request api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	return (*authoring.Service)(&s.clients).FindInconsistencies(ctx, request, reporter)
}

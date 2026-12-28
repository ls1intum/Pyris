package server

import (
	"context"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
)

func (s *Server) RunChat(w http.ResponseWriter, r *http.Request, parameters api.RunChatParams) {
	request, ok := decode[api.RunChatJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureChat, callback.PipelineChat, request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.AnswerChat(ctx, request, api.Value(parameters.Event), reporter)
	})
}

func (s *Server) RunCompetencyExtraction(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunCompetencyExtractionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureCompetencyGeneration, "competency-extraction", request.Execution.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.ExtractCompetencies(ctx, request, reporter)
	})
}

func (s *Server) RunRewriting(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunRewritingJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureRewriting, "rewriting", request.Execution.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.Rewrite(ctx, request, reporter)
	})
}

func (s *Server) RunInconsistencyCheck(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunInconsistencyCheckJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureInconsistencyCheck, "inconsistency-check", request.Execution.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.FindInconsistencies(ctx, request, reporter)
	})
}

func (s *Server) RunTutorSuggestion(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunTutorSuggestionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureTutorSuggestion, "tutor-suggestion", request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.SuggestReply(ctx, request, reporter)
	})
}

func (s *Server) RunAutonomousTutor(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunAutonomousTutorJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureAutonomousTutor, "autonomous-tutor", request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.AnswerPost(ctx, request, reporter)
	})
}

func (s *Server) RunStruggleIntervention(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunStruggleInterventionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureStruggleIntervention, "struggle-intervention", request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.tutor.Intervene(ctx, request, reporter)
	})
}

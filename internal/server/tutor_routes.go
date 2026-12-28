package server

import (
	"context"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
)

func (s *Server) RunChat(w http.ResponseWriter, r *http.Request, p api.RunChatParams) {
	dto, ok := decode[api.RunChatJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Chat, callback.Chat, dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Chat(ctx, dto, api.Value(p.Event), cb)
	})
}

func (s *Server) RunCompetencyExtraction(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunCompetencyExtractionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Competencies, "competency-extraction", dto.Execution.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Competencies(ctx, dto, cb)
	})
}

func (s *Server) RunRewriting(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunRewritingJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Rewrite, "rewriting", dto.Execution.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Rewrite(ctx, dto, cb)
	})
}

func (s *Server) RunInconsistencyCheck(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunInconsistencyCheckJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Inconsistency, "inconsistency-check", dto.Execution.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Inconsistency(ctx, dto, cb)
	})
}

func (s *Server) RunTutorSuggestion(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunTutorSuggestionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Tutor, "tutor-suggestion", dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Suggest(ctx, dto, cb)
	})
}

func (s *Server) RunAutonomousTutor(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunAutonomousTutorJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Autonomous, "autonomous-tutor", dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Autonomous(ctx, dto, cb)
	})
}

func (s *Server) RunStruggleIntervention(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunStruggleInterventionJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.Struggle, "struggle-intervention", dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.tutor.Struggle(ctx, dto, cb)
	})
}

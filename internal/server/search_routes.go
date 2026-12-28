package server

// This file contains the two routes for searching.

import (
	"context"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

// RunGlobalSearch starts a run that answers a question from the whole
// installation.
func (s *Server) RunGlobalSearch(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.RunGlobalSearchJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, "", callback.PipelineGlobalSearch, request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.search.AnswerGlobalSearch(ctx, request, reporter)
	})
}

// SearchLectures searches lecture content and returns the results directly.
func (s *Server) SearchLectures(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.SearchLecturesJSONRequestBody](w, r)
	if !ok || !permitsInstallation(w, r, request.ArtemisBaseUrl) {
		return
	}
	if issue := s.registry.ValidateSelection(string(api.Value(request.Selection))); issue != nil {
		reject(w, 400, issue)
		return
	}
	ctx, finish := telemetry.StartRun(r.Context(), "lecture-search", "")
	results, err := s.search.SearchLectures(ctx, request)
	finish(err)
	if err != nil {
		rejectFailure(w, err)
		return
	}
	if results == nil {
		results = []api.LectureSearchResultDTO{}
	}
	respondJSON(w, 200, results)
}

package server

import (
	"context"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

func (s *Server) RunGlobalSearch(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.RunGlobalSearchJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, "", callback.GlobalSearch, dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.search.Global(ctx, dto, cb)
	})
}

func (s *Server) SearchLectures(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.SearchLecturesJSONRequestBody](w, r)
	if !ok || !authorized(w, r, dto.ArtemisBaseUrl) {
		return
	}
	if issue := s.registry.ValidateSelection(string(api.Value(dto.Selection))); issue != nil {
		reject(w, 400, issue)
		return
	}
	ctx, finish := telemetry.Start(r.Context(), "lecture-search", "")
	results, err := s.search.Lectures(ctx, dto)
	finish(err)
	if err != nil {
		unavailable(w, err)
		return
	}
	if results == nil {
		results = []api.LectureSearchResultDTO{}
	}
	respond(w, 200, results)
}

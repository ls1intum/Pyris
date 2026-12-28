package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
)

func (s *Server) IngestFaq(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.IngestFaqJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.FAQ, callback.FAQ, dto.Settings, &dto.PyrisFaqWebhookDTO.FaqId, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.ingestion.IngestFAQ(ctx, dto, cb)
	})
}

func (s *Server) DeleteFaqs(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.DeleteFaqsJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.FAQ, callback.FAQ, dto.Settings, &dto.PyrisFaqWebhookDTO.FaqId, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		return s.ingestion.DeleteFAQ(ctx, dto, cb)
	})
}

func (s *Server) DeleteLectures(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.DeleteLecturesJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.accept(w, r, config.DeleteLectures, callback.Ingestion, dto.Settings, nil, func(ctx context.Context, cb callback.Reporter) (callback.Fields, error) {
		s.worker.Cancel(dto.Settings.ArtemisBaseUrl, dto.PyrisLectureUnits)
		return s.ingestion.DeleteLectures(ctx, dto, cb)
	})
}

func updateResult(w http.ResponseWriter, updated bool, err error) {
	switch {
	case err != nil:
		unavailable(w, err)
	case !updated:
		reject(w, 404, "Lecture unit has not been ingested")
	default:
		respond(w, 202, nil)
	}
}

func (s *Server) UpdateLectureMetadata(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.UpdateLectureMetadataJSONRequestBody](w, r)
	if !ok || !authorized(w, r, dto.BaseUrl) {
		return
	}
	updated, err := s.ingestion.Metadata(r.Context(), dto)
	updateResult(w, updated, err)
}

func (s *Server) UpdateLectureVisibility(w http.ResponseWriter, r *http.Request) {
	dto, ok := decode[api.UpdateLectureVisibilityJSONRequestBody](w, r)
	if !ok || !authorized(w, r, dto.BaseUrl) {
		return
	}
	updated, err := s.ingestion.Visibility(r.Context(), dto)
	updateResult(w, updated, err)
}

func (s *Server) FaqCensus(w http.ResponseWriter, r *http.Request, p api.FaqCensusParams) {
	if !authorized(w, r, p.BaseUrl) {
		return
	}
	result, err := s.ingestion.FAQCensus(r.Context(), p.BaseUrl)
	if err != nil {
		unavailable(w, err)
		return
	}
	respond(w, 200, result)
}

func (s *Server) IngestionCensus(w http.ResponseWriter, r *http.Request, course int, p api.IngestionCensusParams) {
	if !authorized(w, r, p.BaseUrl) {
		return
	}
	result, err := s.ingestion.Census(r.Context(), p.BaseUrl, course)
	if err != nil {
		unavailable(w, err)
		return
	}
	respond(w, 200, result)
}

func stateResult(w http.ResponseWriter, found bool, err error) {
	if err != nil {
		unavailable(w, err)
		return
	}
	result := api.IngestionStateResponseDTO{State: "NOT_STARTED"}
	if found {
		result.State = "DONE"
	}
	respond(w, 200, result)
}

func (s *Server) FaqIngestionState(w http.ResponseWriter, r *http.Request, course, faq int, p api.FaqIngestionStateParams) {
	// Older Artemis clients ran URLEncoder before RestClient encoded this
	// query a second time. Only unwrap a fully encoded URL and then check
	// the installation key. Never unescape a path inside a regular URL.
	if !strings.Contains(p.BaseUrl, "://") {
		if raw, err := url.QueryUnescape(p.BaseUrl); err == nil {
			p.BaseUrl = raw
		}
	}
	if !authorized(w, r, p.BaseUrl) {
		return
	}
	found, err := s.ingestion.FAQExists(r.Context(), p.BaseUrl, course, faq)
	stateResult(w, found, err)
}

func (s *Server) LectureIngestionState(w http.ResponseWriter, r *http.Request, course, lecture, unit int, p api.LectureIngestionStateParams) {
	if !authorized(w, r, p.BaseUrl) {
		return
	}
	found, err := s.ingestion.LectureExists(r.Context(), p.BaseUrl, course, lecture, unit)
	stateResult(w, found, err)
}

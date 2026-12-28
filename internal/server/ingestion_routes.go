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
	request, ok := decode[api.IngestFaqJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureFAQIngestion, callback.PipelineFAQ, request.Settings, &request.PyrisFaqWebhookDTO.FaqId, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.ingestion.IngestFAQ(ctx, request, reporter)
	})
}

func (s *Server) DeleteFaqs(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.DeleteFaqsJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureFAQIngestion, callback.PipelineFAQ, request.Settings, &request.PyrisFaqWebhookDTO.FaqId, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		return s.ingestion.DeleteFAQ(ctx, request, reporter)
	})
}

func (s *Server) DeleteLectures(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.DeleteLecturesJSONRequestBody](w, r)
	if !ok {
		return
	}
	s.startRun(w, r, config.FeatureLectureDeletion, callback.PipelineIngestion, request.Settings, nil, func(ctx context.Context, reporter callback.Reporter) (callback.Fields, error) {
		s.worker.CancelUnits(request.Settings.ArtemisBaseUrl, request.PyrisLectureUnits)
		return s.ingestion.DeleteLectures(ctx, request, reporter)
	})
}

func respondUpdated(w http.ResponseWriter, updated bool, err error) {
	switch {
	case err != nil:
		rejectFailure(w, err)
	case !updated:
		reject(w, 404, "Lecture unit has not been ingested")
	default:
		respondJSON(w, 202, nil)
	}
}

func (s *Server) UpdateLectureMetadata(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.UpdateLectureMetadataJSONRequestBody](w, r)
	if !ok || !permitsInstallation(w, r, request.BaseUrl) {
		return
	}
	updated, err := s.ingestion.UpdateMetadata(r.Context(), request)
	respondUpdated(w, updated, err)
}

func (s *Server) UpdateLectureVisibility(w http.ResponseWriter, r *http.Request) {
	request, ok := decode[api.UpdateLectureVisibilityJSONRequestBody](w, r)
	if !ok || !permitsInstallation(w, r, request.BaseUrl) {
		return
	}
	updated, err := s.ingestion.UpdateVisibility(r.Context(), request)
	respondUpdated(w, updated, err)
}

func (s *Server) FaqCensus(w http.ResponseWriter, r *http.Request, parameters api.FaqCensusParams) {
	if !permitsInstallation(w, r, parameters.BaseUrl) {
		return
	}
	result, err := s.ingestion.FAQCensus(r.Context(), parameters.BaseUrl)
	if err != nil {
		rejectFailure(w, err)
		return
	}
	respondJSON(w, 200, result)
}

func (s *Server) IngestionCensus(w http.ResponseWriter, r *http.Request, courseID int, parameters api.IngestionCensusParams) {
	if !permitsInstallation(w, r, parameters.BaseUrl) {
		return
	}
	result, err := s.ingestion.LectureCensus(r.Context(), parameters.BaseUrl, courseID)
	if err != nil {
		rejectFailure(w, err)
		return
	}
	respondJSON(w, 200, result)
}

func respondState(w http.ResponseWriter, found bool, err error) {
	if err != nil {
		rejectFailure(w, err)
		return
	}
	result := api.IngestionStateResponseDTO{State: "NOT_STARTED"}
	if found {
		result.State = "DONE"
	}
	respondJSON(w, 200, result)
}

func (s *Server) FaqIngestionState(w http.ResponseWriter, r *http.Request, courseID, faqID int, parameters api.FaqIngestionStateParams) {
	// Older Artemis clients ran URLEncoder before RestClient encoded this
	// query a second time. Only unwrap a fully encoded URL and then check
	// the installation key. Never unescape a path inside a regular URL.
	if !strings.Contains(parameters.BaseUrl, "://") {
		if decoded, err := url.QueryUnescape(parameters.BaseUrl); err == nil {
			parameters.BaseUrl = decoded
		}
	}
	if !permitsInstallation(w, r, parameters.BaseUrl) {
		return
	}
	found, err := s.ingestion.FAQExists(r.Context(), parameters.BaseUrl, courseID, faqID)
	respondState(w, found, err)
}

func (s *Server) LectureIngestionState(w http.ResponseWriter, r *http.Request, courseID, lectureID, unitID int, parameters api.LectureIngestionStateParams) {
	if !permitsInstallation(w, r, parameters.BaseUrl) {
		return
	}
	found, err := s.ingestion.LectureExists(r.Context(), parameters.BaseUrl, courseID, lectureID, unitID)
	respondState(w, found, err)
}

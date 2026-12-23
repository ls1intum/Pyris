package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/telemetry"
	"github.com/ls1intum/Pyris/internal/vector"
)

func decode[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	dto, err := api.Decode[T](r.Body)
	if err != nil {
		invalid(w, err.Error())
		return dto, false
	}
	return dto, true
}

type execute func(context.Context, callback.Reporter) (callback.Fields, error)

// An accepted run outlives the incoming connection. Keep its ownership
// with the process until the terminal update has been delivered.
func (s *Server) accept(w http.ResponseWriter, r *http.Request, feature, route string, settings api.PipelineExecutionSettingsDTO, id *int, run execute) {
	if !authorized(w, r, settings.ArtemisBaseUrl) {
		return
	}
	if issue := s.registry.Validate(feature, settings); issue != nil {
		reject(w, 400, issue)
		return
	}
	s.jobs.Go(s.ctx, func() {
		ctx, cancel := context.WithCancel(s.ctx)
		defer cancel()
		ctx, finish := telemetry.Start(ctx, route, callback.RunID(settings))
		cb := callback.New(ctx, s.http, route, settings, id)
		defer telemetry.TrackRun(ctx, func() { cb.Finish(nil, callback.Failure("restart", "Iris had to restart. Please try again.", nil)) })()
		if route == callback.GlobalSearch {
			select {
			case s.globalSlots <- struct{}{}:
				defer func() { <-s.globalSlots }()
			case <-ctx.Done():
				finish(ctx.Err())
				return
			}
		}
		err := callback.Execute(ctx, cb, func() (callback.Fields, error) { return run(ctx, cb) })
		finish(err)
	})
	respond(w, 202, nil)
}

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

func unavailable(w http.ResponseWriter, err error) {
	if errors.Is(err, vector.ErrRateLimited) {
		reject(w, 503, map[string]string{"errorMessage": "Weaviate is temporarily rate-limited; retry later"})
	} else {
		reject(w, 500, "Internal Server Error")
	}
	explain(w, err.Error())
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

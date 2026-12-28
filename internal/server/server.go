// Package server connects the generated HTTP interface to Pyris pipelines.
package server

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ls1intum/Pyris/api"
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/worker"
)

type Tutor interface {
	AnswerChat(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error)
	SuggestReply(ctx context.Context, request api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	AnswerPost(ctx context.Context, request api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	Intervene(ctx context.Context, request api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	ExtractCompetencies(ctx context.Context, request api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	Rewrite(ctx context.Context, request api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	FindInconsistencies(ctx context.Context, request api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
}

type Ingestion interface {
	worker.Processor
	IngestFAQ(ctx context.Context, request api.FaqIngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	DeleteFAQ(ctx context.Context, request api.FaqDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	DeleteLectures(ctx context.Context, request api.LecturesDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	UpdateMetadata(ctx context.Context, update api.LectureUnitMetadataUpdateDTO) (found bool, err error)
	UpdateVisibility(ctx context.Context, update api.LectureUnitVisibilityUpdateDTO) (found bool, err error)
	FAQCensus(ctx context.Context, baseURL string) (api.FaqCensusDTO, error)
	LectureCensus(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error)
	FAQExists(ctx context.Context, baseURL string, courseID, faqID int) (bool, error)
	LectureExists(ctx context.Context, baseURL string, courseID, lectureID, unitID int) (bool, error)
}

type Search interface {
	SearchLectures(ctx context.Context, request api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error)
	AnswerGlobalSearch(ctx context.Context, request api.GlobalSearchRequestDTO, reporter callback.Reporter) (callback.Fields, error)
}

type Server struct {
	ctx               context.Context
	cfg               *config.Config
	bootID            string
	version           *string
	registry          *config.FeatureRegistry
	httpClient        *http.Client
	tutor             Tutor
	ingestion         Ingestion
	search            Search
	databaseReady     func(context.Context) error
	worker            *worker.Worker
	globalSearchSlots chan struct{}
	runs              guard.WaitGroup
}

func New(ctx context.Context, cfg *config.Config, httpClient *http.Client, tutor Tutor, ingestion Ingestion, search Search, databaseReady func(context.Context) error) *Server {
	registry := cfg.CheckFeatures()
	bootID := uuid.NewString()
	// Set by the image build. A local build has no version and leaves the field out.
	var version *string
	if value := os.Getenv("PYRIS_VERSION"); value != "" {
		version = &value
	}
	return &Server{ctx: ctx, cfg: cfg, httpClient: httpClient, tutor: tutor, ingestion: ingestion, search: search, databaseReady: databaseReady, bootID: bootID, version: version,
		registry: registry, worker: worker.New(cfg.IngestionWorker, bootID, registry, httpClient, ingestion), globalSearchSlots: make(chan struct{}, 100)}
}

// RunWorker stops claiming lectures when accept ends and keeps the running
// ones alive until ctx ends.
func (s *Server) RunWorker(ctx, accepting context.Context) { s.worker.Run(ctx, accepting) }

func (s *Server) Drain() { s.runs.Wait() }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api.HandlerWithOptions(s, api.StdHTTPServerOptions{BaseRouter: mux, ErrorHandlerFunc: rejectParameters})
	if s.cfg.APIDocsEnabled {
		mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(contract.OpenAPI)
		})
		mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><title>Pyris API</title><link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css"><div id="api"></div><script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:"/openapi.json",dom_id:"#api"})</script>`)
		})
		mux.HandleFunc("GET /redoc", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><title>Pyris API</title><redoc spec-url="/openapi.json"></redoc><script src="https://cdn.jsdelivr.net/npm/redoc@2/bundles/redoc.standalone.js"></script>`)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		defer func() { recorder.log(r, time.Since(start)) }()
		w = recorder
		// ServeMux normally redirects a path with a missing slash with a
		// 301 (which can turn POST into GET) and lets HEAD reach GET handlers.
		// Match the original service's 307 and exact methods instead.
		if strings.Contains(r.URL.Path, "//") {
			reject(w, 404, "Not Found")
			return
		}
		if r.URL.Path == "/api/v1/health" {
			redirectTo(w, r, r.URL.Path+"/")
			return
		}
		_, pattern := mux.Handler(r)
		if pattern == "" || r.Method == http.MethodHead {
			if allowed := allowedMethod(mux, r); allowed != "" {
				w.Header().Set("Allow", allowed)
				reject(w, 405, "Method Not Allowed")
				return
			}
			if strings.HasSuffix(r.URL.Path, "/") {
				target := r.Clone(r.Context())
				target.URL.Path = strings.TrimSuffix(target.URL.Path, "/")
				if target.URL.Path != "" && allowedMethod(mux, target) != "" {
					redirectTo(w, r, target.URL.Path)
					return
				}
			}
			reject(w, 404, "Not Found")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			mux.ServeHTTP(w, r)
			return
		}
		token := r.Header.Get("Authorization")
		if token == "" {
			reject(w, 401, config.AdmissionError{Type: "not_authenticated", Message: "Requires authentication"})
			return
		}
		key := s.cfg.Authenticate(token)
		if key == nil {
			rejectForbidden(w)
			return
		}
		ctx := context.WithValue(r.Context(), apiKeyContextKey{}, key)
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func redirectTo(w http.ResponseWriter, r *http.Request, path string) {
	// Relative redirects also work behind a TLS-terminating reverse proxy.
	target := url.URL{Path: path, RawQuery: r.URL.RawQuery}
	w.Header().Set("Location", target.RequestURI())
	w.WriteHeader(http.StatusTemporaryRedirect)
}

func allowedMethod(mux *http.ServeMux, r *http.Request) string {
	probe := r.Clone(r.Context())
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		probe.Method = method
		if _, pattern := mux.Handler(probe); pattern != "" {
			return method
		}
	}
	return ""
}

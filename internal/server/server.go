package server

// This file contains the server, the interfaces it needs and the handler around
// the generated routes.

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

// Tutor contains the pipelines that generate text for students, tutors and
// instructors. internal/tutor implements it. Every method runs until its result
// is complete and returns the fields of the last callback.
type Tutor interface {
	// AnswerChat answers the last message of a chat. event is empty, or names
	// what happened in Artemis if Iris starts the conversation itself.
	AnswerChat(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error)
	// SuggestReply proposes a reply to a post for a tutor.
	SuggestReply(ctx context.Context, request api.CommunicationTutorSuggestionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	// AnswerPost answers a post without a tutor and says how sure it is.
	AnswerPost(ctx context.Context, request api.AutonomousTutorPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	// Intervene decides whether a student who struggles gets help, and writes
	// it.
	Intervene(ctx context.Context, request api.StruggleInterventionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	// ExtractCompetencies proposes competencies for a course description.
	ExtractCompetencies(ctx context.Context, request api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	// Rewrite improves an FAQ or a problem statement.
	Rewrite(ctx context.Context, request api.RewritingPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
	// FindInconsistencies compares a problem statement with its repositories.
	FindInconsistencies(ctx context.Context, request api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error)
}

// Ingestion stores and removes course content. internal/ingest implements it.
// The processor of the worker is a part of it, because the server creates the
// worker.
type Ingestion interface {
	worker.Processor
	// IngestFAQ stores an FAQ or replaces it.
	IngestFAQ(ctx context.Context, request api.FaqIngestionPipelineExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	// DeleteFAQ removes an FAQ.
	DeleteFAQ(ctx context.Context, request api.FaqDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	// DeleteLectures removes lecture units.
	DeleteLectures(ctx context.Context, request api.LecturesDeletionExecutionDto, reporter callback.Reporter) (callback.Fields, error)
	// UpdateMetadata changes names and links. found is false if the unit is not
	// indexed.
	UpdateMetadata(ctx context.Context, update api.LectureUnitMetadataUpdateDTO) (found bool, err error)
	// UpdateVisibility changes the release date and the hidden slides. found is
	// false if the unit is not indexed.
	UpdateVisibility(ctx context.Context, update api.LectureUnitVisibilityUpdateDTO) (found bool, err error)
	// FAQCensus lists the stored FAQs of an installation.
	FAQCensus(ctx context.Context, baseURL string) (api.FaqCensusDTO, error)
	// LectureCensus lists the stored lecture units of a course.
	LectureCensus(ctx context.Context, baseURL string, courseID int) (api.IngestionCensusDTO, error)
	// FAQExists reports whether an FAQ is stored.
	FAQExists(ctx context.Context, baseURL string, courseID, faqID int) (bool, error)
	// LectureExists reports whether a lecture unit is stored.
	LectureExists(ctx context.Context, baseURL string, courseID, lectureID, unitID int) (bool, error)
}

// Search finds course content. internal/search implements it.
type Search interface {
	// SearchLectures returns the lecture units that fit a question.
	SearchLectures(ctx context.Context, request api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error)
	// AnswerGlobalSearch answers a question and names its sources. It returns
	// the fields of the last callback.
	AnswerGlobalSearch(ctx context.Context, request api.GlobalSearchRequestDTO, reporter callback.Reporter) (callback.Fields, error)
}

// Server handles the HTTP requests and owns the runs that they started.
type Server struct {
	// ctx is the context of the process. All runs are derived from it.
	ctx context.Context
	cfg *config.Config
	// bootID is different after each start, so that Artemis notices a restart.
	bootID string
	// version is the version of the image, or nil for a local build.
	version *string
	// registry knows which features can run.
	registry   *config.FeatureRegistry
	httpClient *http.Client
	tutor      Tutor
	ingestion  Ingestion
	search     Search
	// databaseReady returns nil if the vector database answers.
	databaseReady func(context.Context) error
	worker        *worker.Worker
	// globalSearchSlots limits the global searches that run at the same time to
	// 100. The others wait.
	globalSearchSlots chan struct{}
	// runs contains the accepted runs. See [Server.Drain].
	runs guard.WaitGroup
}

// New returns a server. It does not listen, see [Server.Handler]. ctx must last
// as long as the process, because every run uses it.
func New(ctx context.Context, cfg *config.Config, httpClient *http.Client, tutor Tutor, ingestion Ingestion, search Search, databaseReady func(context.Context) error) *Server {
	registry := cfg.CheckFeatures()
	bootID := uuid.NewString()
	// The build of the image sets the variable. A local build has no version,
	// and the field is missing in the response.
	var version *string
	if value := os.Getenv("PYRIS_VERSION"); value != "" {
		version = &value
	}
	return &Server{ctx: ctx, cfg: cfg, httpClient: httpClient, tutor: tutor, ingestion: ingestion, search: search, databaseReady: databaseReady, bootID: bootID, version: version,
		registry: registry, worker: worker.New(cfg.IngestionWorker, bootID, registry, httpClient, ingestion), globalSearchSlots: make(chan struct{}, 100)}
}

// RunWorker fetches and processes lectures until ctx ends. No new lecture is
// fetched after accepting has ended.
func (s *Server) RunWorker(ctx, accepting context.Context) { s.worker.Run(ctx, accepting) }

// Drain waits until all accepted runs have sent their last callback. Stop the
// HTTP server first, otherwise new runs can begin.
func (s *Server) Drain() { s.runs.Wait() }

// Handler returns the handler for all routes. It adds the documentation pages
// if they are allowed, the API key, the request log and the treatment of
// slashes.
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
		// net/http redirects such paths with 301, which can turn a POST into a
		// GET. It also lets a HEAD request use the handler for GET. Artemis
		// knows the behavior of the Python service: a redirect with 307, and
		// only the exact method.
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
		// Only the documentation pages are outside of this path. They need no
		// key.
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

// redirectTo answers with a redirect to another path and keeps the query. The
// address is relative, so it also works behind a proxy that ends TLS.
func redirectTo(w http.ResponseWriter, r *http.Request, path string) {
	target := url.URL{Path: path, RawQuery: r.URL.RawQuery}
	w.Header().Set("Location", target.RequestURI())
	w.WriteHeader(http.StatusTemporaryRedirect)
}

// allowedMethod returns the method that a path accepts, or an empty string if
// the path does not exist. No path accepts more than one.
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

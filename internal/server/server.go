// Package server connects the generated HTTP interface to Pyris pipelines.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	contract "github.com/ls1intum/Pyris/api"
	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/worker"
)

type Tutor interface {
	Chat(context.Context, api.ChatPipelineExecutionDTO, string, callback.Reporter) (callback.Fields, error)
	Suggest(context.Context, api.CommunicationTutorSuggestionPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
	Autonomous(context.Context, api.AutonomousTutorPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
	Struggle(context.Context, api.StruggleInterventionPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
	Competencies(context.Context, api.CompetencyExtractionPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
	Rewrite(context.Context, api.RewritingPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
	Inconsistency(context.Context, api.InconsistencyCheckPipelineExecutionDTO, callback.Reporter) (callback.Fields, error)
}

type Ingestion interface {
	worker.Processor
	IngestFAQ(context.Context, api.FaqIngestionPipelineExecutionDto, callback.Reporter) (callback.Fields, error)
	DeleteFAQ(context.Context, api.FaqDeletionExecutionDto, callback.Reporter) (callback.Fields, error)
	DeleteLectures(context.Context, api.LecturesDeletionExecutionDto, callback.Reporter) (callback.Fields, error)
	Metadata(context.Context, api.LectureUnitMetadataUpdateDTO) (bool, error)
	Visibility(context.Context, api.LectureUnitVisibilityUpdateDTO) (bool, error)
	FAQCensus(context.Context, string) (api.FaqCensusDTO, error)
	Census(context.Context, string, int) (api.IngestionCensusDTO, error)
	FAQExists(context.Context, string, int, int) (bool, error)
	LectureExists(context.Context, string, int, int, int) (bool, error)
}

type Search interface {
	Lectures(context.Context, api.LectureSearchRequestDTO) ([]api.LectureSearchResultDTO, error)
	Global(context.Context, api.GlobalSearchRequestDTO, callback.Reporter) (callback.Fields, error)
}

type Server struct {
	ctx         context.Context
	cfg         *config.Config
	boot        string
	version     *string
	registry    *config.Registry
	http        *http.Client
	tutor       Tutor
	ingestion   Ingestion
	search      Search
	ready       func(context.Context) error
	worker      *worker.Worker
	globalSlots chan struct{}
	jobs        guard.WaitGroup
}

func New(ctx context.Context, cfg *config.Config, client *http.Client, tutor Tutor, ingest Ingestion, search Search, ready func(context.Context) error) *Server {
	registry := cfg.Registry()
	boot := uuid.NewString()
	// Set by the image build. A local build has no version and leaves the field out.
	var version *string
	if v := os.Getenv("PYRIS_VERSION"); v != "" {
		version = &v
	}
	return &Server{ctx: ctx, cfg: cfg, http: client, tutor: tutor, ingestion: ingest, search: search, ready: ready, boot: boot, version: version,
		registry: registry, worker: worker.New(cfg.IngestionWorker, boot, registry, client, ingest), globalSlots: make(chan struct{}, 100)}
}

// RunWorker stops claiming lectures when accept ends and keeps the running
// ones alive until ctx ends.
func (s *Server) RunWorker(ctx, accept context.Context) { s.worker.Run(ctx, accept) }
func (s *Server) Drain()                                { s.jobs.Wait() }

func respond(w http.ResponseWriter, status int, value any) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"detail":"Internal Server Error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func reject(w http.ResponseWriter, status int, detail any) {
	switch detail := detail.(type) {
	case string:
		explain(w, detail)
	case config.AdmissionError:
		explain(w, detail.Message)
	case *config.AdmissionError:
		explain(w, detail.Message)
	}
	respond(w, status, map[string]any{"detail": detail})
}

func forbidden(w http.ResponseWriter) {
	reject(w, 403, config.AdmissionError{Type: "not_authorized", Message: "Permission denied"})
}

func invalid(w http.ResponseWriter, message string) {
	explain(w, message)
	respond(w, 422, api.ValidationError{StatusCode: 10422, Message: message})
}

func bindingError(w http.ResponseWriter, r *http.Request, err error) {
	var required *api.RequiredParamError
	var bad *api.InvalidParamFormatError
	switch {
	case errors.As(err, &required):
		invalid(w, "query."+required.ParamName+": Field required (missing)")
	case errors.As(err, &bad):
		invalid(w, "path."+bad.ParamName+": Input should be a valid integer (int_parsing)")
	default:
		invalid(w, "Invalid request parameter (value_error)")
	}
}

type keyContext struct{}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api.HandlerWithOptions(s, api.StdHTTPServerOptions{BaseRouter: mux, ErrorHandlerFunc: bindingError})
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
		out := &recorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		defer func() { out.log(r, time.Since(start)) }()
		w = out
		// ServeMux normally redirects a path with a missing slash with a
		// 301 (which can turn POST into GET) and lets HEAD reach GET handlers.
		// Match the original service's 307 and exact methods instead.
		if strings.Contains(r.URL.Path, "//") {
			reject(w, 404, "Not Found")
			return
		}
		if r.URL.Path == "/api/v1/health" {
			redirectPath(w, r, r.URL.Path+"/")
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
					redirectPath(w, r, target.URL.Path)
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
			forbidden(w)
			return
		}
		ctx := context.WithValue(r.Context(), keyContext{}, key)
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

// recorder keeps what the request log needs. The body never appears there.
type recorder struct {
	http.ResponseWriter
	status int
	reason string
}

func (w *recorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Artemis polls the health and ingestion state all day, and proxies and
// scanners ask for pages that do not exist. Both would bury the runs in the log.
func (w *recorder) log(r *http.Request, duration time.Duration) {
	if w.status < 400 && r.Method == http.MethodGet || w.status == 404 && !strings.HasPrefix(r.URL.Path, "/api/") {
		return
	}
	attrs := []any{"method", r.Method, "path", r.URL.Path, "status", w.status, "duration", duration.Round(time.Millisecond)}
	if w.status < 400 {
		slog.InfoContext(r.Context(), "HTTP request", attrs...)
		return
	}
	if w.reason != "" {
		attrs = append(attrs, "reason", w.reason)
	}
	slog.WarnContext(r.Context(), "HTTP request rejected", attrs...)
}

func explain(w http.ResponseWriter, reason string) {
	if out, ok := w.(*recorder); ok {
		out.reason = reason
	}
}

func redirectPath(w http.ResponseWriter, r *http.Request, path string) {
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

func authorized(w http.ResponseWriter, r *http.Request, url string) bool {
	key := r.Context().Value(keyContext{}).(*config.APIKey)
	if !key.Permits(url) {
		forbidden(w)
		return false
	}
	if _, ok := config.NormalizeBaseURL(url); !ok {
		invalid(w, "Invalid Artemis base URL (value_error)")
		return false
	}
	return true
}

func (s *Server) Health(w http.ResponseWriter, r *http.Request, p api.HealthParams) {
	if base := api.Value(p.XArtemisBaseUrl); base != "" {
		key := r.Context().Value(keyContext{}).(*config.APIKey)
		if !key.Permits(base) {
			forbidden(w)
			return
		}
		s.worker.Register(base, key)
	}
	db := api.ModuleStatus{Status: "UP", MetaData: api.Ptr(s.cfg.Weaviate.URL())}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.ready(ctx); err != nil {
		db.Status = "DEGRADED"
		db.Error = api.Ptr("Weaviate reported not ready.")
	}
	respond(w, 200, api.IrisHealthResponse{IsHealthy: s.registry.Health.Status != "DOWN", BootId: s.boot, Version: s.version, Modules: map[string]api.ModuleStatus{"Pipelines": s.registry.Health, "Weaviate Vector Database": db}})
}

func (s *Server) Variants(w http.ResponseWriter, r *http.Request, feature string) {
	variants, ok := s.registry.Variants(feature)
	if !ok {
		reject(w, 400, fmt.Sprintf("Unknown feature: %s", feature))
		return
	}
	respond(w, 200, variants)
}

package server

// This file answers questions about the state of Pyris.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
)

// Health reports the state of the models and of the database. The request also
// announces an installation: if it names its address, the worker starts to
// fetch its lectures.
//
// An unavailable database does not make Pyris unhealthy, because the chat works
// without it.
func (s *Server) Health(w http.ResponseWriter, r *http.Request, parameters api.HealthParams) {
	if baseURL := api.Value(parameters.XArtemisBaseUrl); baseURL != "" {
		key := r.Context().Value(apiKeyContextKey{}).(*config.APIKey)
		if !key.Permits(baseURL) {
			rejectForbidden(w)
			return
		}
		s.worker.RegisterInstallation(baseURL, key)
	}
	database := api.ModuleStatus{Status: "UP", MetaData: api.Ptr(s.cfg.Weaviate.URL())}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.databaseReady(ctx); err != nil {
		database.Status = "DEGRADED"
		database.Error = api.Ptr("Weaviate reported not ready.")
	}
	respondJSON(w, 200, api.IrisHealthResponse{IsHealthy: s.registry.Health.Status != "DOWN", BootId: s.bootID, Version: s.version, Modules: map[string]api.ModuleStatus{"Pipelines": s.registry.Health, "Weaviate Vector Database": database}})
}

// Variants lists the variants of a feature.
func (s *Server) Variants(w http.ResponseWriter, r *http.Request, feature string) {
	variants, ok := s.registry.Variants(feature)
	if !ok {
		reject(w, 400, fmt.Sprintf("Unknown feature: %s", feature))
		return
	}
	respondJSON(w, 200, variants)
}

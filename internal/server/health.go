package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
)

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

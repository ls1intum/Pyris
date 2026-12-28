package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/telemetry"
	"github.com/ls1intum/Pyris/internal/vector"
	"github.com/ls1intum/Pyris/internal/watchdog"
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
		defer watchdog.TrackRun(ctx, func() { cb.Finish(nil, callback.Failure("restart", "Iris had to restart. Please try again.", nil)) })()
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

func unavailable(w http.ResponseWriter, err error) {
	if errors.Is(err, vector.ErrRateLimited) {
		reject(w, 503, map[string]string{"errorMessage": "Weaviate is temporarily rate-limited; retry later"})
	} else {
		reject(w, 500, "Internal Server Error")
	}
	explain(w, err.Error())
}

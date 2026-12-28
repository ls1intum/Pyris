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
	decoded, err := api.Decode[T](r.Body)
	if err != nil {
		rejectInvalid(w, err.Error())
		return decoded, false
	}
	return decoded, true
}

type pipelineRun func(context.Context, callback.Reporter) (callback.Fields, error)

// An accepted run outlives the incoming connection. Keep its ownership
// with the process until the terminal update has been delivered.
func (s *Server) startRun(w http.ResponseWriter, r *http.Request, feature, pipeline string, settings api.PipelineExecutionSettingsDTO, contentID *int, run pipelineRun) {
	if !permitsInstallation(w, r, settings.ArtemisBaseUrl) {
		return
	}
	if issue := s.registry.ValidateRequest(feature, settings); issue != nil {
		reject(w, 400, issue)
		return
	}
	s.runs.Go(s.ctx, func() {
		ctx, cancel := context.WithCancel(s.ctx)
		defer cancel()
		ctx, finish := telemetry.StartRun(ctx, pipeline, callback.RunID(settings))
		sender := callback.NewSender(ctx, s.httpClient, pipeline, settings, contentID)
		defer watchdog.TrackRun(ctx, func() { sender.Finish(nil, callback.Failure("restart", "Iris had to restart. Please try again.", nil)) })()
		if pipeline == callback.PipelineGlobalSearch {
			select {
			case s.globalSearchSlots <- struct{}{}:
				defer func() { <-s.globalSearchSlots }()
			case <-ctx.Done():
				finish(ctx.Err())
				return
			}
		}
		err := callback.Execute(ctx, sender, func() (callback.Fields, error) { return run(ctx, sender) })
		finish(err)
	})
	respondJSON(w, 202, nil)
}

func rejectFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, vector.ErrRateLimited) {
		reject(w, 503, map[string]string{"errorMessage": "Weaviate is temporarily rate-limited; retry later"})
	} else {
		reject(w, 500, "Internal Server Error")
	}
	noteReason(w, err.Error())
}

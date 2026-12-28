package server

// This file starts runs, which continue after the response.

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

// decode reads the body and answers the request itself if it is invalid. The
// caller must stop if the second result is false.
func decode[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	decoded, err := api.Decode[T](r.Body)
	if err != nil {
		rejectInvalid(w, err.Error())
		return decoded, false
	}
	return decoded, true
}

// pipelineRun executes a pipeline and returns the fields of the last callback.
type pipelineRun func(context.Context, callback.Reporter) (callback.Fields, error)

// startRun checks a request, answers it and runs the pipeline in the
// background.
//
// feature selects the models to check and is empty for the global search.
// pipeline is the name in the callback address. contentID is the FAQ of the
// run, or nil.
//
// The run belongs to the process and not to the request. It goes on after the
// connection has been closed and ends with the last callback.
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
		// If the process has to end, the user gets an error instead of waiting
		// forever.
		defer watchdog.TrackRun(ctx, func() { sender.Finish(nil, callback.Failure("restart", "Iris had to restart. Please try again.", nil)) })()
		// A search waits here for a free slot. The pipelines of the chat have
		// no such limit.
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

// rejectFailure answers a direct request that failed. Artemis repeats the
// request later for an overloaded database (503), but not for another error
// (500). The error itself only appears in the log.
func rejectFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, vector.ErrRateLimited) {
		reject(w, 503, map[string]string{"errorMessage": "Weaviate is temporarily rate-limited; retry later"})
	} else {
		reject(w, 500, "Internal Server Error")
	}
	noteReason(w, err.Error())
}

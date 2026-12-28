package callback

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/ls1intum/Pyris/internal/llm"
)

type delivery struct {
	fields     Fields
	isTerminal bool
	delivered  chan bool
	isFlush    bool
}

func (s *Sender) deliver(update delivery) bool {
	ingestion := s.pipeline == PipelineIngestion || s.pipeline == PipelineFAQ
	if ingestion {
		for _, key := range []string{"stageName", "stageProgress", "stageTotal"} {
			if value, ok := update.fields[key]; ok {
				s.stickyFields[key] = value
			}
		}
	}
	frame := s.frame(update.fields)
	usage, _ := frame["tokens"].([]llm.Usage)
	if s.pipeline == PipelineChat && s.deliveredUsages > 0 && len(usage) > 0 {
		frame["tokens"] = usage[min(s.deliveredUsages, len(usage)):]
	}
	attempts := 1
	if ingestion || s.pipeline == PipelineChat && frame["final"] == true || update.isTerminal && s.pipeline == "struggle-intervention" {
		attempts = 3
	}
	var status int
	var err error
	for i := range attempts {
		if i > 0 {
			wait := time.Duration(i) * s.retryStep
			if ingestion {
				wait *= 5
			}
			select {
			case <-s.ctx.Done():
				return false
			case <-time.After(wait):
			}
		}
		status, err = s.post("status", frame, 200*time.Second, nil)
		if err == nil {
			if s.pipeline == PipelineChat {
				s.deliveredUsages = max(s.deliveredUsages, len(usage))
			}
			s.undeliveredFields = nil
			return true
		}
		if status == 401 || status == 403 || status == 404 || s.ctx.Err() != nil {
			break
		}
	}
	if !update.isTerminal && (ingestion || s.pipeline == PipelineChat && frame["final"] == true) {
		s.undeliveredFields = maps.Clone(frame)
		// Keep the entire list so the next attempt subtracts sent usage once.
		if len(usage) > 0 {
			s.undeliveredFields["tokens"] = slices.Clone(usage)
		}
	}
	if s.ctx.Err() == nil {
		slog.WarnContext(s.ctx, "Could not deliver Artemis update", "terminal", update.isTerminal, "status", status, "error", err)
	}
	return false
}

func (s *Sender) post(action string, payload Fields, timeout time.Duration, result any) (int, error) {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.runURL+"/"+action, bytes.NewReader(encoded))
	if err != nil {
		return 0, errors.New("invalid callback URL")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// Older Artemis versions use the callback token as run ID in this URL.
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return 0, fmt.Errorf("callback transport failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, errors.New("callback rejected")
	}
	if result != nil {
		return resp.StatusCode, json.NewDecoder(resp.Body).Decode(result)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, err
}

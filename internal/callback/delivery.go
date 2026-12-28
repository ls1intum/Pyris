package callback

// This file sends single messages and repeats them.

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

// delivery is one entry of the queue.
type delivery struct {
	fields Fields
	// isTerminal marks the last message of a run. The queue stops after it.
	isTerminal bool
	// delivered gets the result if somebody waits for it. It is nil otherwise.
	// It has room for one value, so the queue never waits for the reader.
	delivered chan bool
	// isFlush marks an entry without a message. It only tells the waiting
	// caller that everything before it has been handled.
	isFlush bool
}

// deliver sends one message and returns whether Artemis accepted it.
//
// Messages that must not get lost have three attempts: those of an ingestion,
// the answer of a chat, and the last message of a struggle intervention. If the
// answer of a chat or a message of an ingestion cannot be delivered at all, its
// fields are kept and sent with the next message. After the last message of a
// run there is no next one, so it is lost.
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
	// Artemis adds the token counts of all chat messages, but the pipelines
	// pass the whole list each time. Only the new entries are sent.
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
		// Artemis refuses the credential or no longer knows the run with 401,
		// 403 and 404. Another attempt would not change that.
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
		// Keep the whole list, so that the next message subtracts the delivered
		// entries only once.
		if len(usage) > 0 {
			s.undeliveredFields["tokens"] = slices.Clone(usage)
		}
	}
	if s.ctx.Err() == nil {
		slog.WarnContext(s.ctx, "Could not deliver Artemis update", "terminal", update.isTerminal, "status", status, "error", err)
	}
	return false
}

// post sends payload to an action of the run, "status" or "command", and
// decodes the reply into result unless it is nil. It returns the HTTP status,
// or 0 if there was no response.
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
		// The URL is removed from the error. Older Artemis versions use the
		// callback token as run ID in it.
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

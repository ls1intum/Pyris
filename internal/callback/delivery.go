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
	fields   Fields
	terminal bool
	ack      chan bool
	barrier  bool
}

func (s *Sender) deliver(d delivery) bool {
	ingestion := s.feature == Ingestion || s.feature == FAQ
	if ingestion {
		for _, key := range []string{"stageName", "stageProgress", "stageTotal"} {
			if v, ok := d.fields[key]; ok {
				s.sticky[key] = v
			}
		}
	}
	frame := s.frame(d.fields)
	usage, _ := frame["tokens"].([]llm.Usage)
	if s.feature == Chat && s.billed > 0 && len(usage) > 0 {
		frame["tokens"] = usage[min(s.billed, len(usage)):]
	}
	attempts := 1
	if ingestion || s.feature == Chat && frame["final"] == true || d.terminal && s.feature == "struggle-intervention" {
		attempts = 3
	}
	var status int
	var err error
	for i := range attempts {
		if i > 0 {
			wait := time.Duration(i) * s.retryUnit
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
			if s.feature == Chat {
				s.billed = max(s.billed, len(usage))
			}
			s.pending = nil
			return true
		}
		if status == 401 || status == 403 || status == 404 || s.ctx.Err() != nil {
			break
		}
	}
	if !d.terminal && (ingestion || s.feature == Chat && frame["final"] == true) {
		s.pending = maps.Clone(frame)
		// Keep the entire list so the next attempt subtracts sent usage once.
		if len(usage) > 0 {
			s.pending["tokens"] = slices.Clone(usage)
		}
	}
	if s.ctx.Err() == nil {
		slog.WarnContext(s.ctx, "Could not deliver Artemis update", "terminal", d.terminal, "status", status, "error", err)
	}
	return false
}

func (s *Sender) post(action string, payload Fields, timeout time.Duration, result any) (int, error) {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	b, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/"+action, bytes.NewReader(b))
	if err != nil {
		return 0, errors.New("invalid callback URL")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		// Older Artemis versions use the callback token as run ID in this URL.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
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

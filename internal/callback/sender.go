package callback

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
)

// Sender serializes one run's updates. A delayed progress POST must never
// overtake a later answer, and a slow Artemis must not block reading model
// tokens. A single worker owns delivery, retry and usage accounting.
type Sender struct {
	ctx               context.Context
	client            *http.Client
	runURL            string
	token             string
	pipeline          string
	contentID         *int
	deliveries        chan delivery
	stopped           chan struct{}
	mu                sync.Mutex
	closed            bool
	draftTimer        *time.Timer
	draftStarted      bool
	draft             strings.Builder
	cleanDraft        func(string) string
	stickyFields      Fields
	undeliveredFields Fields
	deliveredUsages   int
	retryStep         time.Duration
}

func NewSender(ctx context.Context, client *http.Client, pipeline string, settings api.PipelineExecutionSettingsDTO, contentID *int) *Sender {
	path := "pipelines/" + pipeline
	if pipeline == PipelineIngestion {
		path = "webhooks/ingestion"
	}
	if pipeline == PipelineFAQ {
		path = "webhooks/ingestion/faqs"
	}
	runURL := strings.TrimRight(settings.ArtemisBaseUrl, "/") + "/api/iris/internal/" + path + "/runs/" + url.PathEscape(RunID(settings))
	sender := &Sender{ctx: ctx, client: client, token: string(settings.AuthenticationToken), runURL: runURL, pipeline: pipeline, contentID: contentID,
		deliveries: make(chan delivery, 16), stopped: make(chan struct{}), stickyFields: Fields{}, retryStep: time.Second}
	if api.Value(settings.StreamResponse) && (pipeline == PipelineChat || pipeline == PipelineGlobalSearch) {
		sender.draftTimer = time.NewTimer(0)
		sender.draftTimer.Stop()
	}
	if contentID != nil {
		sender.stickyFields["id"] = *contentID
	}
	go guard.Do(ctx, sender.deliverUntilFinished)
	return sender
}

func (s *Sender) Update(fields Fields) bool {
	return s.queue(delivery{fields: fields, delivered: make(chan bool, 1)})
}

func (s *Sender) Progress(fields Fields) { s.queue(delivery{fields: fields}) }

func (s *Sender) Flush() { s.queue(delivery{isFlush: true, delivered: make(chan bool, 1)}) }

func (s *Sender) Finish(fields Fields, err error) bool {
	final := Fields{}
	maps.Copy(final, fields)
	final["runState"] = "FINISHED"
	if err != nil {
		final["runState"] = "FAILED"
		message := "Fatal error."
		var code any
		var known *failure
		if errors.As(err, &known) {
			message = known.message
			if known.code != "" {
				code = known.code
			}
		}
		final["error"] = Fields{"message": message, "code": code}
	}
	return s.queue(delivery{fields: final, isTerminal: true, delivered: make(chan bool, 1)})
}

func (s *Sender) queue(update delivery) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	if update.isTerminal {
		s.closed = true
	}
	s.mu.Unlock()
	select {
	case s.deliveries <- update:
	case <-s.stopped:
		return false
	case <-s.ctx.Done():
		return false
	}
	if update.delivered == nil {
		return true
	}
	select {
	case ok := <-update.delivered:
		return ok
	case <-s.stopped:
		select {
		case ok := <-update.delivered:
			return ok
		default:
			return false
		}
	case <-s.ctx.Done():
		return false
	}
}

func (s *Sender) AppendDraft(text string, clean func(string) string) {
	if s.draftTimer == nil || text == "" {
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.draft.WriteString(text)
		s.cleanDraft = clean
		if !s.draftStarted {
			// Coalesce the first burst of tokens without waiting a full update interval.
			s.draftStarted = true
			s.draftTimer.Reset(20 * time.Millisecond)
		}
	}
	s.mu.Unlock()
}

func (s *Sender) ResetDraft() {
	s.mu.Lock()
	s.draft.Reset()
	s.mu.Unlock()
}

func (s *Sender) deliverUntilFinished() {
	defer close(s.stopped)
	var tick <-chan time.Time
	if s.draftTimer != nil {
		defer s.draftTimer.Stop()
		tick = s.draftTimer.C
	}
	var sequence, failures int
	lastDraft := ""
	for {
		select {
		case <-s.ctx.Done():
			return
		case update := <-s.deliveries:
			ok := true
			if !update.isFlush {
				if update.fields["final"] == true {
					tick = nil
				}
				ok = s.deliver(update)
			}
			if update.delivered != nil {
				update.delivered <- ok
			}
			if update.isTerminal {
				return
			}
		case <-tick:
			s.draftTimer.Reset(350 * time.Millisecond)
			s.mu.Lock()
			text, clean := s.draft.String(), s.cleanDraft
			s.mu.Unlock()
			if clean != nil {
				cleaned, err := guard.Call(s.ctx, func() (string, error) { return clean(text), nil })
				if err != nil {
					tick = nil
					continue
				}
				text = cleaned
			}
			if text == lastDraft {
				continue
			}
			sequence++
			fields := s.frame(Fields{"partialSeq": sequence, "partialResult": text})
			maps.DeleteFunc(fields, func(_ string, value any) bool { return value == nil })
			status, err := s.post("status", fields, 2*time.Second, nil)
			if err == nil {
				lastDraft = text
				failures = 0
				continue
			}
			failures++
			if status == 401 || status == 403 || status == 404 || failures >= 5 {
				tick = nil
				slog.WarnContext(s.ctx, "Stopped streaming the draft to Artemis", "status", status, "error", err)
			}
		}
	}
}

func (s *Sender) SendCommand(command Fields) (bool, error) {
	var reply struct{ Applied bool }
	_, err := s.post("command", command, 10*time.Second, &reply)
	return err == nil && reply.Applied, err
}

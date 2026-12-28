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
	ctx                  context.Context
	client               *http.Client
	base, token, feature string
	id                   *int
	updates              chan delivery
	done                 chan struct{}
	mu                   sync.Mutex
	closed               bool
	draftTimer           *time.Timer
	draftStarted         bool
	text                 strings.Builder
	clean                func(string) string
	sticky               Fields
	pending              Fields
	billed               int
	retryUnit            time.Duration
}

func New(ctx context.Context, client *http.Client, feature string, settings api.PipelineExecutionSettingsDTO, id *int) *Sender {
	path := "pipelines/" + feature
	if feature == Ingestion {
		path = "webhooks/ingestion"
	}
	if feature == FAQ {
		path = "webhooks/ingestion/faqs"
	}
	base := strings.TrimRight(settings.ArtemisBaseUrl, "/") + "/api/iris/internal/" + path + "/runs/" + url.PathEscape(RunID(settings))
	s := &Sender{ctx: ctx, client: client, token: string(settings.AuthenticationToken), base: base, feature: feature, id: id,
		updates: make(chan delivery, 16), done: make(chan struct{}), sticky: Fields{}, retryUnit: time.Second}
	if api.Value(settings.StreamResponse) && (feature == Chat || feature == GlobalSearch) {
		s.draftTimer = time.NewTimer(0)
		s.draftTimer.Stop()
	}
	if id != nil {
		s.sticky["id"] = *id
	}
	go guard.Do(ctx, s.loop)
	return s
}

func (s *Sender) Update(fields Fields) bool {
	return s.queue(delivery{fields: fields, ack: make(chan bool, 1)})
}

func (s *Sender) Progress(fields Fields) { s.queue(delivery{fields: fields}) }

func (s *Sender) Flush() { s.queue(delivery{barrier: true, ack: make(chan bool, 1)}) }

func (s *Sender) Finish(fields Fields, err error) bool {
	final := Fields{}
	maps.Copy(final, fields)
	final["runState"] = "FINISHED"
	if err != nil {
		final["runState"] = "FAILED"
		message := "Fatal error."
		var code any
		var f *failure
		if errors.As(err, &f) {
			message = f.message
			if f.code != "" {
				code = f.code
			}
		}
		final["error"] = Fields{"message": message, "code": code}
	}
	return s.queue(delivery{fields: final, terminal: true, ack: make(chan bool, 1)})
}

func (s *Sender) queue(d delivery) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	if d.terminal {
		s.closed = true
	}
	s.mu.Unlock()
	select {
	case s.updates <- d:
	case <-s.done:
		return false
	case <-s.ctx.Done():
		return false
	}
	if d.ack == nil {
		return true
	}
	select {
	case ok := <-d.ack:
		return ok
	case <-s.done:
		select {
		case ok := <-d.ack:
			return ok
		default:
			return false
		}
	case <-s.ctx.Done():
		return false
	}
}

func (s *Sender) Delta(text string, clean func(string) string) {
	if s.draftTimer == nil || text == "" {
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.text.WriteString(text)
		s.clean = clean
		if !s.draftStarted {
			// Coalesce the first burst of tokens without waiting a full update interval.
			s.draftStarted = true
			s.draftTimer.Reset(20 * time.Millisecond)
		}
	}
	s.mu.Unlock()
}

func (s *Sender) ResetDelta() {
	s.mu.Lock()
	s.text.Reset()
	s.mu.Unlock()
}

func (s *Sender) loop() {
	defer close(s.done)
	var tick <-chan time.Time
	if s.draftTimer != nil {
		defer s.draftTimer.Stop()
		tick = s.draftTimer.C
	}
	var seq, failures int
	last := ""
	for {
		select {
		case <-s.ctx.Done():
			return
		case d := <-s.updates:
			ok := true
			if !d.barrier {
				if d.fields["final"] == true {
					tick = nil
				}
				ok = s.deliver(d)
			}
			if d.ack != nil {
				d.ack <- ok
			}
			if d.terminal {
				return
			}
		case <-tick:
			s.draftTimer.Reset(350 * time.Millisecond)
			s.mu.Lock()
			text, clean := s.text.String(), s.clean
			s.mu.Unlock()
			if clean != nil {
				cleaned, err := guard.Call(s.ctx, func() (string, error) { return clean(text), nil })
				if err != nil {
					tick = nil
					continue
				}
				text = cleaned
			}
			if text == last {
				continue
			}
			seq++
			fields := s.frame(Fields{"partialSeq": seq, "partialResult": text})
			maps.DeleteFunc(fields, func(_ string, v any) bool { return v == nil })
			status, err := s.post("status", fields, 2*time.Second, nil)
			if err == nil {
				last = text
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

func (s *Sender) Command(command Fields) (bool, error) {
	var reply struct{ Applied bool }
	_, err := s.post("command", command, 10*time.Second, &reply)
	return err == nil && reply.Applied, err
}

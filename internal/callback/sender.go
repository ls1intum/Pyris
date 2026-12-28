package callback

// This file contains the queue of a run and the streaming of the draft.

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

// Sender sends the messages of one run. It is the [Reporter] of the running
// service. All methods can be called from several goroutines.
//
// The fields below cleanDraft belong to the goroutine of
// [Sender.deliverUntilFinished] and need no lock.
type Sender struct {
	// ctx is the context of the run. Nothing is sent after it has ended.
	ctx    context.Context
	client *http.Client
	// runURL is the callback address of the run without the action.
	runURL string
	// token authenticates the callbacks.
	token    string
	pipeline string
	// contentID is the ID of the lecture unit or the FAQ, or nil.
	contentID *int
	// deliveries is the queue. A pipeline waits when 16 messages are in it.
	deliveries chan delivery
	// stopped is closed when the goroutine has ended.
	stopped chan struct{}
	// mu protects closed, draftStarted, draft and cleanDraft.
	mu sync.Mutex
	// closed is true once the last message is in the queue. Later messages are
	// refused.
	closed bool
	// draftTimer fires when the next draft is due. It is nil if Artemis did not
	// ask for a draft.
	draftTimer *time.Timer
	// draftStarted is true once the timer has been started for the first text.
	draftStarted bool
	draft        strings.Builder
	cleanDraft   func(string) string
	// stickyFields are part of every message, for example the current stage of
	// an ingestion.
	stickyFields Fields
	// undeliveredFields are the fields of an important message that Artemis did
	// not get.
	undeliveredFields Fields
	// deliveredUsages is the number of usage records that Artemis already has.
	deliveredUsages int
	// retryStep is the unit of the pauses between attempts, one second except
	// in tests.
	retryStep time.Duration
}

// NewSender returns the sender for one run and starts its goroutine. The
// goroutine ends after [Sender.Finish] or when ctx ends.
//
// pipeline is one of the constants of this package or the name of the pipeline
// in the callback address. contentID is the lecture unit or the FAQ of the run
// and is nil for all others.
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

// Update implements [Reporter].
func (s *Sender) Update(fields Fields) bool {
	return s.queue(delivery{fields: fields, delivered: make(chan bool, 1)})
}

// Progress implements [Reporter].
func (s *Sender) Progress(fields Fields) { s.queue(delivery{fields: fields}) }

// Flush implements [Reporter].
func (s *Sender) Flush() { s.queue(delivery{isFlush: true, delivered: make(chan bool, 1)}) }

// Finish sends the last message with the result of the pipeline, or with its
// error, and returns whether Artemis accepted it. Only the first call sends
// something.
//
// An error that is not a [Failure] becomes the text "Fatal error.".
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

// queue puts an entry into the queue and waits for its result if the entry asks
// for it. It returns false if the run is finished or canceled.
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
	// The goroutine can end between the delivery and this select. The result is
	// there in that case.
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

// AppendDraft implements [Reporter].
func (s *Sender) AppendDraft(text string, clean func(string) string) {
	if s.draftTimer == nil || text == "" {
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.draft.WriteString(text)
		s.cleanDraft = clean
		if !s.draftStarted {
			// Wait a moment for the first words, but not for a whole interval.
			s.draftStarted = true
			s.draftTimer.Reset(20 * time.Millisecond)
		}
	}
	s.mu.Unlock()
}

// ResetDraft implements [Reporter]. The next draft is empty, so the text
// disappears for the user as well.
func (s *Sender) ResetDraft() {
	s.mu.Lock()
	s.draft.Reset()
	s.mu.Unlock()
}

// deliverUntilFinished is the goroutine of the run. It sends the messages in
// order and, in between, the draft.
//
// A draft is sent every 350 milliseconds if it has changed. It has one attempt
// and 2 seconds, because the next draft replaces it anyway. After five failures
// in a row, or if Artemis refuses the run, no more drafts are sent. The run
// itself continues.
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
				// No draft may follow the answer.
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
			// A draft only contains fields with a value. Null would delete what
			// earlier messages have set.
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

// SendCommand implements [Reporter].
func (s *Sender) SendCommand(command Fields) (bool, error) {
	var reply struct{ Applied bool }
	_, err := s.post("command", command, 10*time.Second, &reply)
	return err == nil && reply.Applied, err
}

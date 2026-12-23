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
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
)

const (
	Ingestion    = "ingestion"
	FAQ          = "faqs"
	Chat         = "chat"
	GlobalSearch = "global-search"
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

type delivery struct {
	fields   Fields
	terminal bool
	ack      chan bool
	barrier  bool
}

func RunID(settings api.PipelineExecutionSettingsDTO) string {
	if id := api.Value(settings.RunId); id != "" {
		return id
	}
	return string(settings.AuthenticationToken)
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
func (s *Sender) Flush()                 { s.queue(delivery{barrier: true, ack: make(chan bool, 1)}) }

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

// Defaults match the endpoint-specific status DTOs. In particular a null
// result is not an empty chat answer, and search arrays must not be null.
func (s *Sender) frame(fields Fields) Fields {
	f := Fields{"runState": "RUNNING", "error": nil, "tokens": []llm.Usage{}, "result": nil}
	switch s.feature {
	case Chat:
		for _, k := range []string{"final", "partialResult", "partialSeq", "sessionTitle", "activities", "activitySeq", "messageActivities", "suggestedContext", "compaction"} {
			f[k] = nil
		}
		f["suggestions"] = []string{}
	case GlobalSearch:
		for _, k := range []string{"answer", "partialResult", "partialSeq", "stage"} {
			f[k] = nil
		}
		for _, k := range []string{"sources", "entitySources", "stageSources", "citationSourceTypes"} {
			f[k] = []any{}
		}
	case Ingestion, FAQ:
		for _, k := range []string{"id", "displayPageNumbers", "stageName", "stageProgress", "stageTotal"} {
			f[k] = nil
		}
	case "tutor-suggestion":
		f["artifact"] = nil
	case "autonomous-tutor":
		f["confidence"] = nil
	case "struggle-intervention":
		for _, k := range []string{"action", "confidence", "rationale", "anchor_file", "anchor_line", "inline_hint", "resolved", "closing_sentence", "episode_label"} {
			f[k] = nil
		}
	case "competency-extraction":
		f["result"] = []any{}
	case "rewriting":
		f["result"], f["improvement"] = "", ""
		f["suggestions"], f["inconsistencies"] = []string{}, []string{}
	case "inconsistency-check":
		f["result"] = ""
	}
	maps.Copy(f, s.sticky)
	maps.Copy(f, s.pending)
	maps.Copy(f, fields)
	if usage, ok := f["tokens"].([]llm.Usage); ok && usage == nil {
		f["tokens"] = []llm.Usage{}
	}
	return f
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

func (s *Sender) Command(command Fields) (bool, error) {
	var reply struct{ Applied bool }
	_, err := s.post("command", command, 10*time.Second, &reply)
	return err == nil && reply.Applied, err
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

// Execute closes the delivery stream exactly once, including when a
// provider panics. A revoked job no longer owns its callback lease.
func Execute(ctx context.Context, s *Sender, run func() (Fields, error)) error {
	start := time.Now()
	fields, err := guard.Call(ctx, run)
	attrs := []any{"duration", time.Since(start).Round(time.Millisecond)}
	if s.id != nil {
		attrs = append(attrs, "id", *s.id)
	}
	switch {
	case ctx.Err() != nil:
		slog.InfoContext(ctx, "Run canceled", attrs...)
		return ctx.Err()
	case err != nil:
		slog.ErrorContext(ctx, "Run failed", append(attrs, "error", describe(err))...)
	default:
		slog.InfoContext(ctx, "Run finished", attrs...)
	}
	if !s.Finish(fields, err) && err == nil {
		err = errors.New("terminal callback failed")
	}
	return err
}

var urlQuery = regexp.MustCompile(`(https?://[^\s"'?]+)\?[^\s"']+`)

// RedactURLs removes the query of every link. Video links can carry an access
// token there.
func RedactURLs(text string) string { return urlQuery.ReplaceAllString(text, "$1?...") }

// describe adds the causes that a failure hides from Artemis.
func describe(err error) string {
	text := err.Error()
	var f *failure
	for errors.As(err, &f) && f.cause != nil {
		err = f.cause
		text = strings.TrimSuffix(text, ".") + ": " + err.Error()
	}
	return RedactURLs(text)
}

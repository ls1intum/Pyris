package callback

// This file tests the order, the repetition and the content of the messages
// with a small Artemis.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/telemetry"
)

// newSender returns a sender whose messages arrive at handler. handler returns
// the HTTP status. The pauses between attempts are shortened.
func newSender(t *testing.T, pipeline string, stream bool, handler func(Fields) int) *Sender {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" || !strings.HasSuffix(r.URL.Path, "/runs/unique-run/status") {
			t.Error("wrong callback authentication or run id")
		}
		var body Fields
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		w.WriteHeader(handler(body))
	}))
	t.Cleanup(server.Close)
	sender := NewSender(t.Context(), server.Client(), pipeline, api.PipelineExecutionSettingsDTO{AuthenticationToken: "fixture", RunId: api.Ptr("unique-run"),
		ArtemisBaseUrl: server.URL, StreamResponse: &stream}, nil)
	sender.retryStep = time.Millisecond
	return sender
}

// TestOrderedCallbacksAndBilling protects the order of messages, that nothing
// follows the last one, and that each model call is billed exactly once.
func TestOrderedCallbacksAndBilling(t *testing.T) {
	events := make(chan Fields, 5)
	sender := newSender(t, PipelineChat, false, func(body Fields) int { events <- body; return 200 })
	sender.Progress(Fields{"activitySeq": 1})
	sender.Progress(Fields{"activitySeq": 2})
	sender.Flush()
	usage := llm.Usage{NumInputTokens: 10, NumOutputTokens: 5}
	if !sender.Update(Fields{"result": "reply", "final": true, "tokens": []llm.Usage{usage}}) || !sender.Finish(Fields{"tokens": []llm.Usage{usage, usage}}, nil) {
		t.Fatal("delivery failed")
	}
	if sender.Update(Fields{}) || sender.Finish(nil, errors.New("second")) {
		t.Fatal("sent a frame after terminal delivery")
	}
	if len(events) != 4 {
		t.Fatalf("got %d updates", len(events))
	}
	for _, want := range []float64{1, 2} {
		if event := <-events; event["activitySeq"] != want {
			t.Error("out of order activity")
		}
	}
	first, last := <-events, <-events
	if first["result"] != "reply" || last["result"] != nil || last["runState"] != "FINISHED" {
		t.Fatal("transient result repeated")
	}
	if len(first["tokens"].([]any)) != 1 || len(last["tokens"].([]any)) != 1 {
		t.Error("identical usages of different calls must be billed separately once")
	}
}

// TestUndeliveredAnswerCarriedToTerminal protects the answer of a chat. If its
// message cannot be delivered, the last message contains it, with its token
// counts.
func TestUndeliveredAnswerCarriedToTerminal(t *testing.T) {
	var attempts atomic.Int32
	sender := newSender(t, PipelineChat, false, func(body Fields) int {
		if body["result"] != "pending" || body["final"] != true {
			t.Error("lost result")
		}
		if attempts.Add(1) <= 4 {
			return 503
		}
		if body["runState"] != "FINISHED" || len(body["tokens"].([]any)) != 1 {
			t.Error("lost terminal state or tokens")
		}
		return 200
	})
	if sender.Update(Fields{"result": "pending", "final": true, "tokens": []llm.Usage{{NumInputTokens: 3}}}) || !sender.Finish(nil, nil) || attempts.Load() != 5 {
		t.Fatalf("unexpected retries: %d", attempts.Load())
	}
}

// TestIngestionStickyStagesAndSafeFailure protects the progress bar of an
// ingestion, which needs the stage in every message, and the public text of a
// failure.
func TestIngestionStickyStagesAndSafeFailure(t *testing.T) {
	frames := make(chan Fields, 4)
	sender := newSender(t, PipelineIngestion, false, func(body Fields) int { frames <- body; return 200 })
	sender.Update(Fields{"result": "checkpoint", "displayPageNumbers": []int{1}, "stageName": "slides", "stageProgress": 2, "stageTotal": 3})
	sender.Progress(Fields{})
	sender.Finish(nil, Failure("VECTOR_STORE_WRITE_FAILED", "Unable to index.", errors.New("sensitive provider response")))
	first, second, third := <-frames, <-frames, <-frames
	if first["result"] != "checkpoint" || second["result"] != nil || third["displayPageNumbers"] != nil || third["stageName"] != "slides" || third["stageProgress"] != float64(2) {
		t.Error("incorrect stage lifecycle")
	}
	if third["runState"] != "FAILED" || !reflect.DeepEqual(third["error"], Fields{"message": "Unable to index.", "code": "VECTOR_STORE_WRITE_FAILED"}) {
		t.Fatal("failure leaked internal detail or lost its code")
	}
}

// TestPartialResetAndStop protects the draft: a reset empties it, and no draft
// arrives after the answer.
func TestPartialResetAndStop(t *testing.T) {
	events := make(chan Fields, 10)
	sender := newSender(t, PipelineChat, true, func(frame Fields) int { events <- frame; return 200 })
	next := func() Fields {
		select {
		case frame := <-events:
			return frame
		case <-time.After(4 * time.Second):
			t.Fatal("no frame")
			return nil
		}
	}
	sender.AppendDraft("ab", nil)
	sender.AppendDraft("c", nil)
	if frame := next(); frame["partialResult"] != "abc" || frame["partialSeq"] != float64(1) {
		t.Fatalf("invalid draft %v", frame)
	}
	sender.ResetDraft()
	if frame := next(); frame["partialResult"] != "" || frame["partialSeq"] != float64(2) {
		t.Fatalf("stale draft %v", frame)
	}
	sender.Update(Fields{"result": "answer", "final": true})
	sender.AppendDraft("late", nil)
	sender.Finish(nil, nil)
	if next()["result"] != "answer" || next()["runState"] != "FINISHED" || len(events) != 0 {
		t.Fatal("partial overtook final answer")
	}
}

// TestDraftIsCleanedOnlyWhenSent protects the processor. Cleaning reads the
// whole draft, and doing it for every token took seconds for a long answer.
func TestDraftIsCleanedOnlyWhenSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(draftRecorder, 10)
		sender := NewSender(t.Context(), &http.Client{Transport: events}, PipelineChat, api.PipelineExecutionSettingsDTO{
			ArtemisBaseUrl: "http://artemis.test", StreamResponse: api.Ptr(true),
		}, nil)
		cleaned := 0
		for range 5000 {
			sender.AppendDraft("a[src:1]", func(text string) string { cleaned++; return strings.ReplaceAll(text, "[src:1]", "") })
		}
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		if draft := <-events; draft["partialResult"] != strings.Repeat("a", 5000) || cleaned != 1 {
			t.Errorf("cleaned %d times: %.20v", cleaned, draft["partialResult"])
		}
		sender.Finish(nil, nil)
	})
}

// TestCommandAndLegacyCallback protects the reply to a command, and Artemis
// versions that use the token as run ID.
func TestCommandAndLegacyCallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer credential" || !strings.Contains(r.URL.Path, "/chat/runs/credential/") {
			t.Error("legacy credential was not used for run id")
		}
		if strings.HasSuffix(r.URL.Path, "/command") {
			_, _ = w.Write([]byte(`{"applied":true}`))
		}
	}))
	defer server.Close()
	sender := NewSender(t.Context(), server.Client(), PipelineChat, api.PipelineExecutionSettingsDTO{AuthenticationToken: "credential", ArtemisBaseUrl: server.URL + "/"}, nil)
	if applied, err := sender.SendCommand(Fields{"type": "pointOut"}); err != nil || !applied {
		t.Fatal("command result missing")
	}
	if !sender.Finish(nil, nil) {
		t.Error("terminal update failed")
	}
}

// TestRevocationAndPanics makes sure that a panic becomes a general error
// message, that this message is repeated, and that a canceled run sends
// nothing.
func TestRevocationAndPanics(t *testing.T) {
	var calls atomic.Int32
	failing := newSender(t, "struggle-intervention", false, func(frame Fields) int {
		if frame["runState"] != "FAILED" || frame["error"].(Fields)["message"] != "Fatal error." {
			t.Error("panic leaked")
		}
		if calls.Add(1) == 1 {
			return 503
		}
		return 200
	})
	if Execute(t.Context(), failing, func() (Fields, error) { panic("sensitive") }) == nil || calls.Load() != 2 {
		t.Fatal("terminal decision wasn't retried")
	}
	ctx, cancel := context.WithCancel(t.Context())
	sender := NewSender(ctx, http.DefaultClient, PipelineIngestion, api.PipelineExecutionSettingsDTO{}, nil)
	cancel()
	if sender.Finish(nil, nil) {
		t.Error("canceled job acknowledged")
	}
	<-sender.stopped
}

// TestFailureIsLoggedWithItsCause makes sure that the log explains a failure
// without credentials, and that Artemis gets only the public text.
func TestFailureIsLoggedWithItsCause(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(telemetry.NewLogger(&log))
	defer slog.SetDefault(previous)

	ctx, finish := telemetry.StartRun(t.Context(), PipelineIngestion, "secret-run")
	sender := newSender(t, PipelineIngestion, false, func(frame Fields) int {
		if frame["error"].(Fields)["message"] != "Could not read the video." {
			t.Error("the cause reached Artemis")
		}
		return 403
	})
	sender.contentID = new(17)
	cause := Failure("", "Could not read the video.", Failure("", "Download failed.", errors.New("GET https://video.test/a.m3u8?jwt=secret-token: 404")))
	finish(Execute(ctx, sender, func() (Fields, error) { return nil, cause }))
	for _, want := range []string{
		"level=ERROR", "pipeline=ingestion", "run=run-", "id=17",
		"Could not read the video: Download failed: GET https://video.test/a.m3u8?... 404",
		"Could not deliver Artemis update", "status=403",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing %q in %s", want, &log)
		}
	}
	if strings.Contains(log.String(), "secret") || strings.Contains(log.String(), "fixture") {
		t.Errorf("credential in the log: %s", &log)
	}
}

// TestLastLogLineNamesModelsAndCost makes sure that the log shows which models a
// run used and what they cost, and that it never shows a cost that is too low.
func TestLastLogLineNamesModelsAndCost(t *testing.T) {
	call := func(model string, cost *float64) llm.Usage { return llm.Usage{Model: model, TotalCostUSD: cost} }
	for _, test := range []struct {
		name  string
		usage []llm.Usage
		err   error
		want  string
	}{
		{"several calls", []llm.Usage{call("cloud", new(0.0012)), call("local", new(0.0)), call("cloud", new(0.0003))}, nil, `msg="Run finished" duration=X models=cloud,local cost_usd=0.0015`},
		{"failed run", []llm.Usage{call("cloud", new(0.0012))}, errors.New("broken"), `msg="Run failed" duration=X models=cloud cost_usd=0.0012 error=`},
		{"unknown cost", []llm.Usage{call("cloud", new(0.0012)), call("new", nil)}, nil, `msg="Run finished" duration=X models=cloud,new` + "\n"},
		{"no model", nil, nil, `msg="Run finished" duration=X` + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(telemetry.NewLogger(&log))
			defer slog.SetDefault(previous)
			sender := newSender(t, PipelineChat, false, func(Fields) int { return 200 })
			_ = Execute(t.Context(), sender, func() (Fields, error) { return Fields{"tokens": test.usage}, test.err })
			got := regexp.MustCompile(`duration=[^ \n]+`).ReplaceAllString(log.String(), "duration=X")
			if !strings.Contains(got, test.want) {
				t.Errorf("missing %q in %s", test.want, got)
			}
		})
	}
}

// draftRecorder replaces the network and records the messages. Tests with
// virtual time cannot use a real connection.
type draftRecorder chan Fields

// RoundTrip records the message and accepts it.
func (r draftRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var frame Fields
	if err := json.NewDecoder(req.Body).Decode(&frame); err != nil {
		return nil, err
	}
	r <- frame
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

// TestDraftPacing protects how a draft feels: the first words appear almost at
// once, later ones at a steady pace. It uses virtual time, so that it also
// holds on a busy machine.
func TestDraftPacing(t *testing.T) {
	for _, pipeline := range []string{PipelineChat, PipelineGlobalSearch} {
		t.Run(pipeline, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				events := make(draftRecorder, 10)
				requireDraft := func(sequence float64, text string) {
					t.Helper()
					synctest.Wait()
					if len(events) != 1 {
						t.Fatalf("expected one draft, got %d", len(events))
					}
					if draft := <-events; draft["partialSeq"] != sequence || draft["partialResult"] != text {
						t.Fatalf("expected draft %.0f %q, got %v", sequence, text, draft)
					}
				}
				sender := NewSender(t.Context(), &http.Client{Transport: events}, pipeline, api.PipelineExecutionSettingsDTO{
					ArtemisBaseUrl: "http://artemis.test", AuthenticationToken: "fixture", StreamResponse: api.Ptr(true),
				}, nil)
				// The provider can take seconds to start. Measure from the first text.
				time.Sleep(2 * time.Second)
				sender.AppendDraft("A", nil)
				sender.AppendDraft("B", nil)
				time.Sleep(50 * time.Millisecond)
				requireDraft(1, "AB")
				sender.AppendDraft("C", nil)
				time.Sleep(250 * time.Millisecond)
				synctest.Wait()
				if len(events) != 0 {
					t.Fatal("subsequent updates must still be throttled")
				}
				time.Sleep(100 * time.Millisecond)
				requireDraft(2, "ABC")
				if !sender.Finish(nil, nil) {
					t.Fatal("missing completion")
				}
			})
		})
	}
}

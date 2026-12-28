package ingest

// This file contains what the tests with a database share. They only run in
// Docker, see integration/compose.yml.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/ingest/slides"
	"github.com/ls1intum/Pyris/internal/vector"
)

// dockerConfig returns the settings for the database, or skips the test without
// one.
func dockerConfig(t *testing.T) config.Config {
	t.Helper()
	host := os.Getenv("PYRIS_TEST_INGEST_WEAVIATE_HOST")
	if host == "" {
		t.Skip("requires disposable Weaviate 1.37.9 in Docker")
	}
	port := func(key string) int {
		t.Helper()
		value, err := strconv.Atoi(os.Getenv(key))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	cfg := config.Defaults()
	cfg.Weaviate = config.Weaviate{
		Host: host, Port: port("PYRIS_TEST_INGEST_WEAVIATE_PORT"), GRPCPort: port("PYRIS_TEST_INGEST_WEAVIATE_GRPC_PORT"),
	}
	return cfg
}

// assertCensus fails the test unless the course has exactly one unit with the
// expected fingerprint, and returns its counts.
func assertCensus(t *testing.T, service *Service, baseURL string, courseID int, expectedFingerprint string) api.IngestionCensusUnitDTO {
	t.Helper()
	got, err := service.LectureCensus(t.Context(), baseURL, courseID)
	if err != nil || len(got.Units) != 1 || api.Value(got.Units[0].ContentFingerprint) != expectedFingerprint ||
		api.Value(got.CurrentPipelineVersion) != slides.PipelineVersion || got.Truncated {
		t.Fatalf("lecture census = %#v %v", got, err)
	}
	return got.Units[0]
}

// rejectingWriteTransport damages or rejects writes on their way to the
// database. All other requests pass.
type rejectingWriteTransport struct {
	delegate http.RoundTripper
	// rejectUnits rejects writes of unit records.
	rejectUnits atomic.Bool
	// damagePages changes the text of a chunk.
	damagePages atomic.Bool
	// dropPage removes the last chunk of a batch without an error.
	dropPage atomic.Bool

	// class is a text such as the name of a collection. Batches that contain it
	// are rejected once accept of them have passed. Empty means that none is.
	class string
	// accept is the number of batches with the text class that still pass.
	accept int
}

// RoundTrip sends the request, changes it before, or answers with an error
// itself.
func (tr *rejectingWriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if (tr.class != "" || tr.rejectUnits.Load() || tr.damagePages.Load() || tr.dropPage.Load()) && request.Method == http.MethodPost && request.URL.Path == "/v1/batch/objects" {
		body, err := io.ReadAll(request.Body)
		request.Body.Close()
		if err != nil {
			return nil, err
		}
		if tr.class != "" && bytes.Contains(body, []byte(tr.class)) {
			if tr.accept--; tr.accept < 0 {
				return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"error":"rejected batch"}`))}, nil
			}
		}
		if tr.rejectUnits.Load() && bytes.Contains(body, []byte(`"class":"LectureUnits"`)) {
			return &http.Response{StatusCode: 422, Body: io.NopCloser(strings.NewReader(`{"error":"rejected lecture unit" }`))}, nil
		}
		if (tr.damagePages.Load() || tr.dropPage.Load()) && bytes.Contains(body, []byte(`"class":"Lectures"`)) {
			var payload struct {
				Objects []vector.Object `json:"objects"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				return nil, err
			}
			if tr.dropPage.Load() {
				if count := len(payload.Objects); count > 1 {
					payload.Objects = payload.Objects[:count-1]
				}
			} else {
				payload.Objects[0].Properties["page_text_content"] = "mismatched content"
			}
			body, err = json.Marshal(payload)
			if err != nil {
				return nil, err
			}
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
	}
	return tr.delegate.RoundTrip(request)
}

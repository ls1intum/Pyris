package ingest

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

func assertCensus(t *testing.T, svc *Service, baseURL string, courseID int, expectedFingerprint string) api.IngestionCensusUnitDTO {
	t.Helper()
	got, err := svc.Census(t.Context(), baseURL, courseID)
	if err != nil || len(got.Units) != 1 || api.Value(got.Units[0].ContentFingerprint) != expectedFingerprint ||
		api.Value(got.CurrentPipelineVersion) != slides.PipelineVersion || got.Truncated {
		t.Fatalf("lecture census = %#v %v", got, err)
	}
	return got.Units[0]
}

type rejectingWriteTransport struct {
	delegate    http.RoundTripper
	rejectUnits atomic.Bool
	damagePages atomic.Bool
	dropPage    atomic.Bool

	// Batches with this text are rejected after some are accepted.
	class  string
	accept int
}

func (tr *rejectingWriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if (tr.class != "" || tr.rejectUnits.Load() || tr.damagePages.Load() || tr.dropPage.Load()) && req.Method == http.MethodPost && req.URL.Path == "/v1/batch/objects" {
		body, err := io.ReadAll(req.Body)
		req.Body.Close()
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
				if n := len(payload.Objects); n > 1 {
					payload.Objects = payload.Objects[:n-1]
				}
			} else {
				payload.Objects[0].Properties["page_text_content"] = "mismatched content"
			}
			body, err = json.Marshal(payload)
			if err != nil {
				return nil, err
			}
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
	}
	return tr.delegate.RoundTrip(req)
}

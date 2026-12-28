package vector

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ls1intum/Pyris/internal/config"
)

func TestBatchRetriesOnlyFailedObjects(t *testing.T) {
	var mu sync.Mutex
	var got [][]string
	httpTest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Objects []Object }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		ids := make([]string, len(req.Objects))
		for i, object := range req.Objects {
			ids[i] = object.ID
		}
		mu.Lock()
		defer mu.Unlock()
		got = append(got, ids)
		if len(got) == 1 {
			io.WriteString(w, `[{"id":"second","result":{"status":"FAILED","errors":{"error":[{"message":"read only"}]}}},{"id":"first","result":{"status":"SUCCESS"}}]`)
			return
		}
		io.WriteString(w, `[{"id":"second","result":{"status":"SUCCESS"}}]`)
	}))
	defer httpTest.Close()
	client := &Client{endpoint: httpTest.URL, http: httpTest.Client()}
	err := client.Write(t.Context(), FAQs, []Object{{ID: "first"}, {ID: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || len(got[0]) != 2 || len(got[1]) != 1 || got[1][0] != "second" {
		t.Fatalf("expected the retry to keep the second ID and omit the first, got %v", got)
	}
}

func TestRetryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	err := retry(ctx, func() error {
		cancel()
		return &statusError{code: http.StatusTooManyRequests, message: "rate limited"}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Weaviate can accept a connection and never answer. Six search attempts of
// 30 seconds each would keep a student waiting for three minutes.
func TestSilentDatabaseIsNotSearchedAgain(t *testing.T) {
	attempts := 0
	err := retry(t.Context(), func() error {
		attempts++
		return status.Error(codes.DeadlineExceeded, "context deadline exceeded")
	})
	if status.Code(err) != codes.DeadlineExceeded || attempts != 1 {
		t.Errorf("%d attempts: %v", attempts, err)
	}
	if !transient(status.Error(codes.Unavailable, "connection refused")) || !transient(context.DeadlineExceeded) {
		t.Error("a short outage or a slow write is not retried")
	}
}

func TestTransientBudgetExhaustion(t *testing.T) {
	ctx := context.WithValue(t.Context(), retryContextKey{}, &retryBudget{})
	for _, tt := range []struct {
		code        int
		rateLimited bool
	}{
		{http.StatusTooManyRequests, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusUnprocessableEntity, false},
	} {
		calls := 0
		err := retry(ctx, func() error {
			calls++
			return &statusError{code: tt.code}
		})
		if calls != 1 || errors.Is(err, ErrRateLimited) != tt.rateLimited {
			t.Errorf("HTTP %d: attempts=%d error=%v", tt.code, calls, err)
		}
	}
}

func dialect(t *testing.T) config.Weaviate {
	t.Helper()
	port := os.Getenv("PYRIS_TEST_VECTOR_WEAVIATE_PORT")
	if port == "" {
		t.Skip("requires a disposable local 1.37.9 Weaviate")
	}
	httpPort, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	grpcPort, err := strconv.Atoi(os.Getenv("PYRIS_TEST_VECTOR_WEAVIATE_GRPC_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	return config.Weaviate{Host: "127.0.0.1", Port: httpPort, GRPCPort: grpcPort}
}

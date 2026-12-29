package vector

// This file tests the repetition of failed operations without a database.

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

// TestBatchRetriesOnlyFailedObjects makes sure that a repeated write contains
// only the rows that failed.
func TestBatchRetriesOnlyFailedObjects(t *testing.T) {
	var lock sync.Mutex
	var got [][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Objects []Object }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		ids := make([]string, len(request.Objects))
		for i, object := range request.Objects {
			ids[i] = object.ID
		}
		lock.Lock()
		defer lock.Unlock()
		got = append(got, ids)
		if len(got) == 1 {
			io.WriteString(w, `[{"id":"second","result":{"status":"FAILED","errors":{"error":[{"message":"read only"}]}}},{"id":"first","result":{"status":"SUCCESS"}}]`)
			return
		}
		io.WriteString(w, `[{"id":"second","result":{"status":"SUCCESS"}}]`)
	}))
	defer server.Close()
	client := &Client{endpoint: server.URL, http: server.Client()}
	err := client.Write(t.Context(), FAQs, []Object{{ID: "first"}, {ID: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	lock.Lock()
	defer lock.Unlock()
	if len(got) != 2 || len(got[0]) != 2 || len(got[1]) != 1 || got[1][0] != "second" {
		t.Fatalf("expected the retry to keep the second ID and omit the first, got %v", got)
	}
}

// TestRetryCancellation makes sure that a canceled run does not wait for the
// next attempt.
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

// TestSilentDatabaseIsNotSearchedAgain protects a chat against a database that
// accepts a connection and never answers. Six attempts of 30 seconds would keep
// a student waiting for three minutes.
func TestSilentDatabaseIsNotSearchedAgain(t *testing.T) {
	attempts := 0
	err := retry(t.Context(), func() error {
		attempts++
		return status.Error(codes.DeadlineExceeded, "context deadline exceeded")
	})
	if status.Code(err) != codes.DeadlineExceeded || attempts != 1 {
		t.Errorf("%d attempts: %v", attempts, err)
	}
	if !isTransient(status.Error(codes.Unavailable, "connection refused")) || !isTransient(context.DeadlineExceeded) {
		t.Error("a short outage or a slow write is not retried")
	}
}

// TestTransientBudgetExhaustion protects the difference between an overloaded
// database, which Artemis may ask again later, and a wrong request.
func TestTransientBudgetExhaustion(t *testing.T) {
	ctx := context.WithValue(t.Context(), retryContextKey{}, &retryBudget{})
	for _, tc := range []struct {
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
			return &statusError{code: tc.code}
		})
		if calls != 1 || errors.Is(err, ErrRateLimited) != tc.rateLimited {
			t.Errorf("HTTP %d: attempts=%d error=%v", tc.code, calls, err)
		}
	}
}

// testDatabase returns the address of the database for the tests of this
// package. It skips the test if there is none. The tests delete whole
// collections, so it must be a disposable one.
func testDatabase(t *testing.T) config.Weaviate {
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

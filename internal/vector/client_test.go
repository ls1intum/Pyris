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
	"reflect"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
	"google.golang.org/grpc"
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

// fakeSearch answers the queries of [Client.ConfirmStored]. It returns the
// stored IDs of each query in reverse order.
type fakeSearch struct {
	weaviate.WeaviateClient
	stored map[string]bool
	// fail returns the error of a call. The first call has the number 1.
	fail  func(call int) error
	sizes []int
}

// Search records the number of IDs and returns the stored rows among them.
func (f *fakeSearch) Search(_ context.Context, request *weaviate.SearchRequest, _ ...grpc.CallOption) (*weaviate.SearchReply, error) {
	ids := request.GetFilters().GetValueTextArray().GetValues()
	f.sizes = append(f.sizes, len(ids))
	if f.fail != nil {
		if err := f.fail(len(f.sizes)); err != nil {
			return nil, err
		}
	}
	reply := &weaviate.SearchReply{}
	for _, id := range slices.Backward(ids) {
		if f.stored[id] && len(reply.Results) < int(request.GetLimit()) {
			reply.Results = append(reply.Results, &weaviate.SearchResult{Metadata: &weaviate.MetadataResult{Id: id}})
		}
	}
	return reply, nil
}

// TestConfirmStored makes sure that only rows that the database finds are
// returned, in the order of the caller, and that a failed query never looks
// like missing rows.
func TestConfirmStored(t *testing.T) {
	stored := make(map[string]bool)
	var rows, wanted []Hit
	for i := range 2*confirmBatchSize + 1 {
		row := Hit{ID: strconv.Itoa(i), Properties: map[string]any{"page_number": i}}
		rows = append(rows, row)
		if i%7 != 3 {
			stored[row.ID] = true
			wanted = append(wanted, row)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, tc := range []struct {
		name   string
		rows   []Hit
		fail   func(call int) error
		wanted []Hit
		code   codes.Code
		sizes  []int
	}{
		{name: "several batches", rows: rows, wanted: wanted, sizes: []int{confirmBatchSize, confirmBatchSize, 1}},
		{name: "one row", rows: rows[:1], wanted: rows[:1], sizes: []int{1}},
		{name: "no rows", rows: nil, wanted: []Hit{}},
		{name: "repeated error", rows: rows[:2], wanted: rows[:2], sizes: []int{2, 2}, fail: func(call int) error {
			if call == 1 {
				return status.Error(codes.Unavailable, "connection refused")
			}
			return nil
		}},
		{name: "error in a later batch", rows: rows, code: codes.Internal, sizes: []int{confirmBatchSize, confirmBatchSize}, fail: func(call int) error {
			if call == 2 {
				return status.Error(codes.Internal, "broken segment")
			}
			return nil
		}},
		// This case ends the context, so it has to be the last one.
		{name: "canceled", rows: rows, code: codes.Canceled, sizes: []int{confirmBatchSize}, fail: func(int) error {
			cancel()
			return nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			search := &fakeSearch{stored: stored, fail: tc.fail}
			confirmed, err := (&Client{rpc: search}).ConfirmStored(ctx, FAQs, tc.rows)
			failed := status.Code(err) != tc.code
			if tc.code == codes.Canceled {
				failed = !errors.Is(err, context.Canceled)
			}
			if failed || !reflect.DeepEqual(confirmed, tc.wanted) || !slices.Equal(search.sizes, tc.sizes) {
				t.Errorf("confirmed %d of %d rows with batches %v: %v", len(confirmed), len(tc.rows), search.sizes, err)
			}
		})
	}
}

// TestHasCollectionRetries makes sure that a short overload is neither an error
// nor a missing collection.
func TestHasCollectionRetries(t *testing.T) {
	for _, final := range []int{http.StatusOK, http.StatusNotFound} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			if calls == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.WriteHeader(final)
		}))
		client := &Client{endpoint: server.URL, http: server.Client()}
		exists, err := client.HasCollection(t.Context(), FAQs)
		server.Close()
		if err != nil || exists != (final == http.StatusOK) || calls != 2 {
			t.Errorf("HTTP %d after an overload: %v %v, %d calls", final, exists, err, calls)
		}
	}
}

// TestHasCollectionStopsWithoutAnswer makes sure that all attempts together take
// no longer than one request may.
func TestHasCollectionStopsWithoutAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		silent := &http.Client{Transport: silentTransport{}}
		start := time.Now()
		_, err := (&Client{endpoint: "http://weaviate", http: silent}).HasCollection(t.Context(), FAQs)
		if err == nil || time.Since(start) != requestTimeout {
			t.Errorf("stopped after %v: %v", time.Since(start), err)
		}
	})
}

// silentTransport never answers a request.
type silentTransport struct{}

func (silentTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	<-request.Context().Done()
	return nil, request.Context().Err()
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

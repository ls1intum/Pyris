package vector

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	"github.com/ls1intum/Pyris/internal/guard"
	weaviate "github.com/weaviate/weaviate/grpc/generated/protocol/v1"
)

type Object struct {
	Class      string               `json:"class,omitempty"`
	ID         string               `json:"id"`
	Properties map[string]any       `json:"properties"`
	Vector     []float32            `json:"vector,omitempty"`
	Vectors    map[string][]float32 `json:"vectors,omitempty"`
}

const batchSize = 100

func (c *Client) Write(ctx context.Context, collection string, objects []Object) error {
	c.schemaMu.RLock()
	hasNamedVector := c.namedVectors[collection]
	c.schemaMu.RUnlock()
	ctx = WithRetryBudget(ctx)
	for start := 0; start < len(objects); start += batchSize {
		chunk := objects[start:min(start+batchSize, len(objects))]
		pending := make([]Object, len(chunk))
		copy(pending, chunk)
		for i := range pending {
			pending[i].Class = collection
			if hasNamedVector {
				pending[i].Vectors = map[string][]float32{"default": pending[i].Vector}
				pending[i].Vector = nil
			}
		}
		if err := c.writeBatch(ctx, collection, pending); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) writeBatch(ctx context.Context, collection string, pending []Object) error {
	return retry(ctx, func() error {
		var response []struct {
			ID     string
			Result struct {
				Status string
				Errors struct {
					Error []struct{ Message string }
				}
			}
		}
		body := struct {
			Objects []Object `json:"objects"`
		}{Objects: pending}
		if err := c.request(ctx, http.MethodPost, "/v1/batch/objects", body, &response); err != nil {
			return err
		}
		if len(response) != len(pending) {
			return fmt.Errorf("%s batch write returned %d results for %d objects", collection, len(response), len(pending))
		}
		objects := make(map[string]Object, len(pending))
		for _, object := range pending {
			objects[object.ID] = object
		}
		var failed []Object
		var firstTransient error
		for _, received := range response {
			object, found := objects[received.ID]
			if !found {
				return fmt.Errorf("%s batch write returned unknown or duplicate ID %q", collection, received.ID)
			}
			delete(objects, received.ID)
			if received.Result.Status == "SUCCESS" {
				continue
			}
			var failure error
			if resultErrors := received.Result.Errors.Error; len(resultErrors) > 0 {
				failure = errors.New(resultErrors[0].Message)
			} else {
				failure = fmt.Errorf("unrecognized write status %q", received.Result.Status)
			}
			if !isTransient(failure) {
				return fmt.Errorf("%s batch write: %w", collection, failure)
			}
			if firstTransient == nil {
				firstTransient = failure
			}
			failed = append(failed, object)
		}
		pending = failed
		return firstTransient
	})
}

func (c *Client) Patch(ctx context.Context, collection, id string, properties map[string]any) error {
	return retry(ctx, func() error {
		return c.request(ctx, http.MethodPatch, objectPath(collection, id), Object{Class: collection, ID: id, Properties: properties}, nil)
	})
}

func (c *Client) Get(ctx context.Context, collection, id string) (Object, error) {
	var object Object
	err := retry(ctx, func() error {
		return c.request(ctx, http.MethodGet, objectPath(collection, id)+"?include=vector", nil, &object)
	})
	return object, err
}

func (c *Client) Exists(ctx context.Context, collection, id string) (bool, error) {
	err := retry(ctx, func() error {
		return c.request(ctx, http.MethodHead, objectPath(collection, id), nil, nil)
	})
	if hasStatus(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

func objectPath(collection, id string) string {
	return "/v1/objects/" + url.PathEscape(collection) + "/" + url.PathEscape(id)
}

// Scan iterates a collection by UUID without an offset or a query result cap.
func (c *Client) Scan(ctx context.Context, collection string, properties []string, visit func(Hit) error) error {
	query := Query{Limit: batchSize, Properties: properties}
	var after string
	for {
		rows, err := c.search(ctx, collection, query, after)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := visit(row); err != nil {
				return err
			}
		}
		if len(rows) < batchSize {
			return nil
		}
		last := rows[len(rows)-1].ID
		if last == "" || last == after {
			return fmt.Errorf("%s scan did not advance", collection)
		}
		after = last
	}
}

// Confirm drops stale index entries whose objects cannot be read from storage.
func (c *Client) ConfirmStored(ctx context.Context, collection string, rows []Hit, concurrency int) ([]Hit, error) {
	if len(rows) == 0 {
		return rows, nil
	}
	ctx, cancel := context.WithCancel(WithRetryBudget(ctx))
	defer cancel()
	var workers sync.WaitGroup
	var firstError error
	var once sync.Once
	present := make([]bool, len(rows))
	positions := make(chan int)
	for range min(len(rows), max(1, concurrency)) {
		workers.Go(func() {
			for position := range positions {
				found, err := guard.Call(ctx, func() (bool, error) { return c.Exists(ctx, collection, rows[position].ID) })
				if err != nil {
					once.Do(func() {
						firstError = err
						cancel()
					})
					return
				}
				present[position] = found
			}
		})
	}
send:
	for position := range rows {
		select {
		case positions <- position:
		case <-ctx.Done():
			break send
		}
	}
	close(positions)
	workers.Wait()
	if firstError != nil {
		return nil, firstError
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	confirmed := make([]Hit, 0, len(rows))
	for position, row := range rows {
		if present[position] {
			confirmed = append(confirmed, row)
		}
	}
	return confirmed, nil
}

// Delete removes rows matched by a scoped predicate, checking per-object
// failures and continuing when Weaviate caps the number deleted in one call.
func (c *Client) Delete(ctx context.Context, collection string, filter Filter) (int, error) {
	if c.rpcError != nil {
		return 0, c.rpcError
	}
	if filter.request == nil {
		return 0, fmt.Errorf("refusing unfiltered delete of %s", collection)
	}
	ctx = WithRetryBudget(ctx)
	total := 0
	request := &weaviate.BatchDeleteRequest{Collection: collection, Filters: filter.request}
	for {
		var reply *weaviate.BatchDeleteReply
		if err := retry(ctx, func() error {
			callCtx, cancel := c.rpcContext(ctx)
			defer cancel()
			var err error
			reply, err = c.rpc.BatchDelete(callCtx, request)
			return err
		}); err != nil {
			return total, fmt.Errorf("delete %s: %w", collection, err)
		}
		total += int(reply.GetSuccessful())
		if reply.GetFailed() > 0 {
			return total, fmt.Errorf("%s failed to delete %d of %d matching rows", collection, reply.GetFailed(), reply.GetMatches())
		}
		if reply.GetMatches() <= reply.GetSuccessful() {
			return total, nil
		}
		if reply.GetSuccessful() == 0 {
			return total, fmt.Errorf("%s could not delete %d matching rows", collection, reply.GetMatches())
		}
	}
}

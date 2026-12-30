package vector

// This file creates the collections and completes older ones.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ls1intum/Pyris/internal/guard"
)

// schemaSetup is a running call of [Client.EnsureSchema] that other callers can
// wait for.
type schemaSetup struct {
	// done is closed at the end. err may be read only after that.
	done chan struct{}
	err  error
}

// EnsureSchema creates missing collections and adds missing properties to
// existing ones.
//
// After its first success, a goroutine copies the address of the installation
// in the rows of existing collections to the property base_url_exact and marks
// the finished collections in their description, see
// [Client.backfillExactURLs]. Other properties and the vectors do not change.
//
// Call it before every use of the database. It is fast once it has succeeded.
// Parallel callers share one attempt. After a failure, the next call tries
// again, so Pyris can start before its database.
func (c *Client) EnsureSchema(ctx context.Context) error {
	c.schemaMu.Lock()
	switch {
	case c.schemaReady:
		c.schemaMu.Unlock()
		return nil
	case c.schemaSetup != nil:
		current := c.schemaSetup
		c.schemaMu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-current.done:
			return current.err
		}
	}
	setup := &schemaSetup{done: make(chan struct{})}
	c.schemaSetup = setup
	c.schemaMu.Unlock()

	backfill, err := c.ensureSchemas(ctx)
	c.schemaMu.Lock()
	setup.err = err
	c.schemaReady = err == nil
	c.schemaSetup = nil
	close(setup.done)
	c.schemaMu.Unlock()
	if err == nil && len(backfill) > 0 {
		go guard.Do(c.ctx, func() { c.backfillExactURLs(backfill) })
	}
	return err
}

// ensureSchemas does the work of [Client.EnsureSchema]. It returns the existing
// collections whose rows may need base_url_exact.
func (c *Client) ensureSchemas(ctx context.Context) ([]string, error) {
	var current struct{ Classes []collectionSchema }
	if err := c.request(ctx, http.MethodGet, "/v1/schema", nil, &current); err != nil {
		return nil, err
	}
	byName := make(map[string]collectionSchema, len(current.Classes))
	for _, schema := range current.Classes {
		byName[schema.Class] = schema
	}

	var backfill []string
	for _, desired := range schemas {
		stored, existed := byName[desired.Class]
		if !existed {
			var err error
			stored, existed, err = c.createCollection(ctx, desired)
			if err != nil {
				return nil, err
			}
		}
		if err := c.addMissingProperties(ctx, &stored, desired); err != nil {
			return nil, err
		}

		urlProperty := exactBaseURL.Name
		if desired.Class == FAQs {
			urlProperty = faqBaseURL.Name
		}
		tokenized := hasTokenization(stored, urlProperty, "field")
		c.rememberSchema(stored, tokenized && (desired.Class == FAQs || stored.Description == exactURLMarker))
		if tokenized && existed && desired.Class != FAQs {
			backfill = append(backfill, desired.Class)
		}
	}
	return backfill, nil
}

// createCollection creates a collection and returns its schema. The second
// result is true if the collection already existed: another Pyris can create it
// at the same time.
func (c *Client) createCollection(ctx context.Context, desired collectionSchema) (collectionSchema, bool, error) {
	desired.VectorConfig = defaultVector
	var stored collectionSchema
	if err := c.request(ctx, http.MethodPost, "/v1/schema", desired, &stored); err != nil {
		// Another Pyris can initialize the same collection between the read and create.
		if getErr := c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, &stored); getErr != nil {
			return collectionSchema{}, false, fmt.Errorf("create %s: %w", desired.Class, err)
		}
		return stored, true, nil
	}
	return stored, false, nil
}

// addMissingProperties adds the properties that stored lacks and updates
// stored. A property that another Pyris has just added is fine.
func (c *Client) addMissingProperties(ctx context.Context, stored *collectionSchema, desired collectionSchema) error {
	changed := false
	for _, missing := range desired.Properties {
		if _, found := findProperty(*stored, missing.Name); found {
			continue
		}
		changed = true
		err := c.request(ctx, http.MethodPost, "/v1/schema/"+desired.Class+"/properties", missing, nil)
		if err == nil {
			continue
		}
		var current collectionSchema
		if readErr := c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, &current); readErr == nil {
			if _, found := findProperty(current, missing.Name); found {
				continue
			}
		}
		return fmt.Errorf("add %s.%s: %w", desired.Class, missing.Name, err)
	}
	if changed {
		return c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, stored)
	}
	return nil
}

// EnsureFAQCollection creates the collection for FAQs even if
// [Client.EnsureSchema] has already succeeded. If an operator removes the
// collection while Pyris runs, the next FAQ from Artemis creates it again.
func (c *Client) EnsureFAQCollection(ctx context.Context) error {
	var stored collectionSchema
	err := c.request(ctx, http.MethodGet, "/v1/schema/"+FAQs, nil, &stored)
	if hasStatus(err, http.StatusNotFound) {
		stored, _, err = c.createCollection(ctx, schemas[len(schemas)-1])
	}
	if err != nil {
		return err
	}
	if err := c.addMissingProperties(ctx, &stored, schemas[len(schemas)-1]); err != nil {
		return err
	}
	c.rememberSchema(stored, hasTokenization(stored, faqBaseURL.Name, "field"))
	return nil
}

// HasCollection reports whether a collection exists.
func (c *Client) HasCollection(ctx context.Context, collection string) (bool, error) {
	// The limit covers all attempts, because the FAQ deletion holds its lock meanwhile.
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	err := retry(ctx, func() error {
		return c.request(ctx, http.MethodGet, "/v1/schema/"+collection, nil, nil)
	})
	if hasStatus(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

// rememberSchema stores what later calls need to know about a collection.
func (c *Client) rememberSchema(schema collectionSchema, exact bool) {
	c.schemaMu.Lock()
	defer c.schemaMu.Unlock()
	c.exactBaseURLs[schema.Class] = exact
	_, c.namedVectors[schema.Class] = schema.VectorConfig["default"]
}

// findProperty returns the property of a collection with this name.
func findProperty(schema collectionSchema, name string) (schemaProperty, bool) {
	for _, candidate := range schema.Properties {
		if candidate.Name == name {
			return candidate, true
		}
	}
	return schemaProperty{}, false
}

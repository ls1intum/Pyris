package vector

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ls1intum/Pyris/internal/guard"
)

type schemaSetup struct {
	done chan struct{}
	err  error
}

// Ensure creates missing collections and adds missing properties to earlier
// Pyris schemas. Existing indexes, descriptions and object vectors are preserved.
func (c *Client) Ensure(ctx context.Context) error {
	c.schemasMu.Lock()
	switch {
	case c.schemaReady:
		c.schemasMu.Unlock()
		return nil
	case c.schemaSetup != nil:
		current := c.schemaSetup
		c.schemasMu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-current.done:
			return current.err
		}
	}
	setup := &schemaSetup{done: make(chan struct{})}
	c.schemaSetup = setup
	c.schemasMu.Unlock()

	backfill, err := c.ensureSchemas(ctx)
	c.schemasMu.Lock()
	setup.err = err
	c.schemaReady = err == nil
	c.schemaSetup = nil
	close(setup.done)
	c.schemasMu.Unlock()
	if err == nil && len(backfill) > 0 {
		go guard.Do(c.ctx, func() { c.backfill(backfill) })
	}
	return err
}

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

		exactProp := exactBaseURL.Name
		if desired.Class == FAQs {
			exactProp = faqBaseURL.Name
		}
		tokenized := propertyWithTokenization(stored, exactProp, "field")
		c.rememberSchema(stored, tokenized && (desired.Class == FAQs || stored.Description == exactMarker))
		if tokenized && existed && desired.Class != FAQs {
			backfill = append(backfill, desired.Class)
		}
	}
	return backfill, nil
}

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

func (c *Client) addMissingProperties(ctx context.Context, stored *collectionSchema, desired collectionSchema) error {
	changed := false
	for _, p := range desired.Properties {
		if _, found := findProperty(*stored, p.Name); found {
			continue
		}
		changed = true
		err := c.request(ctx, http.MethodPost, "/v1/schema/"+desired.Class+"/properties", p, nil)
		if err == nil {
			continue
		}
		var current collectionSchema
		if readErr := c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, &current); readErr == nil {
			if _, found := findProperty(current, p.Name); found {
				continue
			}
		}
		return fmt.Errorf("add %s.%s: %w", desired.Class, p.Name, err)
	}
	if changed {
		return c.request(ctx, http.MethodGet, "/v1/schema/"+desired.Class, nil, stored)
	}
	return nil
}

// EnsureFAQs also handles the FAQ collection being removed while Pyris is
// running. A subsequent Artemis push creates it again.
func (c *Client) EnsureFAQs(ctx context.Context) error {
	var stored collectionSchema
	err := c.request(ctx, http.MethodGet, "/v1/schema/"+FAQs, nil, &stored)
	if statusIs(err, http.StatusNotFound) {
		stored, _, err = c.createCollection(ctx, schemas[len(schemas)-1])
	}
	if err != nil {
		return err
	}
	if err := c.addMissingProperties(ctx, &stored, schemas[len(schemas)-1]); err != nil {
		return err
	}
	c.rememberSchema(stored, propertyWithTokenization(stored, faqBaseURL.Name, "field"))
	return nil
}

func (c *Client) HasCollection(ctx context.Context, collection string) (bool, error) {
	err := c.request(ctx, http.MethodGet, "/v1/schema/"+collection, nil, nil)
	if statusIs(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) rememberSchema(schema collectionSchema, exact bool) {
	c.schemasMu.Lock()
	defer c.schemasMu.Unlock()
	c.exact[schema.Class] = exact
	_, c.namedDefault[schema.Class] = schema.VectorConfig["default"]
}

func findProperty(schema collectionSchema, name string) (schemaProperty, bool) {
	for _, p := range schema.Properties {
		if p.Name == name {
			return p, true
		}
	}
	return schemaProperty{}, false
}

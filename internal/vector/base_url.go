package vector

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

const exactURLMarker = "iris:base_url_exact=v1"

// InstanceFilter selects candidate rows. Callers must also compare the stored
// base_url when processing legacy collections whose filter is word-tokenized.
func (c *Client) InstanceFilter(collection, artemisURL string) Filter {
	if collection != FAQs && c.HasExactBaseURLs(collection) {
		return Equal(exactBaseURL.Name, artemisURL)
	}
	return Equal(baseURL.Name, artemisURL)
}

func (c *Client) HasExactBaseURLs(collection string) bool {
	c.schemaMu.RLock()
	defer c.schemaMu.RUnlock()
	return c.exactBaseURLs[collection]
}

func (c *Client) HasExactFAQBaseURLs() bool {
	return c.HasExactBaseURLs(FAQs)
}

func (c *Client) backfillExactURLs(collections []string) {
	for _, collection := range collections {
		if err := c.backfillCollection(c.ctx, collection); err != nil && c.ctx.Err() == nil {
			slog.Warn("Weaviate exact instance filter backfill failed", "collection", collection, "error", err)
		}
	}
}

func (c *Client) backfillCollection(ctx context.Context, collection string) error {
	collapses := false
	spellings := make(map[string]string)
	err := c.Scan(ctx, collection, []string{baseURL.Name, exactBaseURL.Name}, func(row Hit) error {
		artemisURL, _ := row.Properties[baseURL.Name].(string)
		if artemisURL == "" {
			return nil
		}
		normalized := strings.TrimRight(strings.ToLower(artemisURL), "/")
		if prior, ok := spellings[normalized]; ok && prior != artemisURL {
			collapses = true
		}
		spellings[normalized] = artemisURL
		if row.Properties[exactBaseURL.Name] == artemisURL {
			return nil
		}
		err := c.Patch(ctx, collection, row.ID, map[string]any{exactBaseURL.Name: artemisURL})
		if hasStatus(err, http.StatusNotFound) {
			return nil // The object was removed during the migration.
		}
		return err
	})
	if err != nil {
		return err
	}
	if collapses {
		slog.Warn("Weaviate collection has instance URLs that differ only by case or trailing slash", "collection", collection)
		return nil
	}

	var current map[string]json.RawMessage
	path := "/v1/schema/" + collection
	if err := c.request(ctx, http.MethodGet, path, nil, &current); err != nil {
		return err
	}
	marker, _ := json.Marshal(exactURLMarker)
	if string(current["description"]) != string(marker) {
		current["description"] = marker
		if err := c.request(ctx, http.MethodPut, path, current, nil); err != nil {
			return err
		}
	}
	c.schemaMu.Lock()
	c.exactBaseURLs[collection] = true
	c.schemaMu.Unlock()
	return nil
}

package vector

// This file separates the rows of different Artemis installations.
//
// New collections have the property base_url_exact, which is matched as a
// whole. For older collections it is filled in the background. Until this is
// done, filters use the property base_url, which is split into words.

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

// exactURLMarker is the description of a collection in which every row has
// base_url_exact. It is stored in the database, so the work is not repeated at
// every start.
const exactURLMarker = "iris:base_url_exact=v1"

// InstanceFilter returns the filter for the rows of one installation.
// artemisURL must be the address exactly as Artemis sent it.
//
// Unless [Client.HasExactBaseURLs] is true, the filter can also match rows of
// an installation with a similar address. The caller then has to compare the
// property base_url of every row.
func (c *Client) InstanceFilter(collection, artemisURL string) Filter {
	if collection != FAQs && c.HasExactBaseURLs(collection) {
		return Equal(exactBaseURL.Name, artemisURL)
	}
	return Equal(baseURL.Name, artemisURL)
}

// HasExactBaseURLs reports whether [Client.InstanceFilter] matches exactly one
// installation in this collection.
func (c *Client) HasExactBaseURLs(collection string) bool {
	c.schemaMu.RLock()
	defer c.schemaMu.RUnlock()
	return c.exactBaseURLs[collection]
}

// HasExactFAQBaseURLs is [Client.HasExactBaseURLs] for the FAQs. Their property
// base_url itself is matched as a whole in new collections.
func (c *Client) HasExactFAQBaseURLs() bool {
	return c.HasExactBaseURLs(FAQs)
}

// backfillExactURLs fills base_url_exact in the given collections. A failure is
// only logged, because everything works without it, only slower. The next start
// tries again.
func (c *Client) backfillExactURLs(collections []string) {
	for _, collection := range collections {
		if err := c.backfillCollection(c.ctx, collection); err != nil && c.ctx.Err() == nil {
			slog.Warn("Weaviate exact instance filter backfill failed", "collection", collection, "error", err)
		}
	}
}

// backfillCollection copies base_url to base_url_exact in all rows of a
// collection. Then it marks the collection and allows exact filters.
func (c *Client) backfillCollection(ctx context.Context, collection string) error {
	collapses := false
	spellings := make(map[string]string)
	err := c.Scan(ctx, collection, []string{baseURL.Name, exactBaseURL.Name}, func(row Hit) error {
		artemisURL, _ := row.Properties[baseURL.Name].(string)
		if artemisURL == "" {
			return nil
		}
		// Two spellings of the same address would look like two installations
		// after the change, and one of them would lose its rows. The collection
		// keeps the old filter in that case.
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

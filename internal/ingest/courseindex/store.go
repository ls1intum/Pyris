package courseindex

// This file contains the access to the rows of an owner.

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/vector"
)

// Store reads and changes rows. It has no state and can be copied.
type Store struct {
	DB     *vector.Client
	Config *config.Config
}

// CheckIndexed returns an error unless a search finds all objects with the same
// values as written. An accepted write is not enough: the object store and the
// search index are separate, and only the index is searched later.
func (s Store) CheckIndexed(ctx context.Context, collection string, owner Owner, objects []vector.Object) error {
	const batch = 250
	for start := 0; start < len(objects); start += batch {
		written := objects[start:min(len(objects), start+batch)]
		fields := make(map[string]bool)
		byID := make(map[string]vector.Object, len(written))
		for _, object := range written {
			byID[object.ID] = object
			for field := range object.Properties {
				fields[field] = true
			}
		}
		hits, err := s.DB.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.OwnerFilter(collection, owner), vector.IDIn(ObjectIDs(written))),
			Limit:      len(written),
			Properties: slices.Sorted(maps.Keys(fields)),
		})
		if err != nil {
			return err
		}
		if len(hits) != len(written) {
			return fmt.Errorf("%s exposes %d of %d prepared rows", collection, len(hits), len(written))
		}
		for _, hit := range hits {
			expected, found := byID[hit.ID]
			if !found {
				return fmt.Errorf("%s returned an unexpected indexed row %s", collection, hit.ID)
			}
			for field, wanted := range expected.Properties {
				if !sameIndexedProperty(hit.Properties[field], wanted) {
					return fmt.Errorf("%s did not index %s on row %s as written", collection, field, hit.ID)
				}
			}
		}
	}
	return nil
}

// AllOwned returns all rows of the owner that meet condition. It returns an
// error if there could be more than were read, because the caller would then
// change only a part of the rows.
func (s Store) AllOwned(ctx context.Context, collection string, owner Owner, condition vector.Filter, properties []string) ([]vector.Hit, error) {
	rows, capped, err := s.Owned(ctx, collection, owner, condition, s.RowLimit(), properties...)
	if err == nil && capped {
		err = fmt.Errorf("%s mutation reached the unit row limit", collection)
	}
	return rows, err
}

// OwnerFilter returns the filter for an owner including the installation. In an
// old collection, it can match rows of other installations.
func (s Store) OwnerFilter(collection string, owner Owner) vector.Filter {
	return vector.And(owner.Filter(), s.DB.InstanceFilter(collection, owner.BaseURL))
}

// Owned is [Store.Matching] for the rows of one owner. An empty condition adds
// nothing.
func (s Store) Owned(ctx context.Context, collection string, owner Owner, condition vector.Filter, limit int, properties ...string) ([]vector.Hit, bool, error) {
	properties = append(slices.Clone(properties), "base_url")
	return s.Matching(ctx, collection, owner.BaseURL, vector.And(s.OwnerFilter(collection, owner), condition), limit, properties)
}

// Matching returns the rows that match filter, belong to baseURL and can be
// read by their ID. The properties have to include base_url.
//
// The second result is true if the limit was reached before other rows were
// removed. More rows can exist then, even if the result is short.
func (s Store) Matching(ctx context.Context, collection, baseURL string, filter vector.Filter, limit int, properties []string) ([]vector.Hit, bool, error) {
	rows, err := s.DB.Search(ctx, collection, vector.Query{Filter: filter, Limit: limit, Properties: properties})
	if err != nil {
		return nil, false, err
	}
	capped := len(rows) >= limit
	owned := slices.DeleteFunc(rows, func(row vector.Hit) bool {
		return row.Properties["base_url"] != baseURL
	})
	confirmed, err := s.DB.ConfirmStored(ctx, collection, owned, s.Config.LectureIngestion.CensusConfirmConcurrency)
	return confirmed, capped, err
}

// Purge deletes all rows of the owner except those with the IDs in keep.
func (s Store) Purge(ctx context.Context, collection string, owner Owner, keep []string) error {
	filter := vector.And(owner.Filter(), vector.Equal("base_url_exact", owner.BaseURL))
	if !s.DB.HasExactBaseURLs(collection) {
		// The filter also matches similar addresses. The rows are compared
		// first, and then deleted by their IDs.
		rows, capped, err := s.Owned(ctx, collection, owner, vector.Filter{}, s.RowLimit())
		if err != nil {
			return err
		}
		if capped {
			return fmt.Errorf("%s purge hit the unit row limit", collection)
		}
		staleIDs := make([]string, 0, len(rows))
		keepIDs := make(map[string]bool, len(keep))
		for _, id := range keep {
			keepIDs[id] = true
		}
		for _, row := range rows {
			if !keepIDs[row.ID] {
				staleIDs = append(staleIDs, row.ID)
			}
		}
		if len(staleIDs) == 0 {
			return nil
		}
		filter = vector.And(owner.Filter(), vector.IDIn(staleIDs))
	} else if len(keep) > 0 {
		filter = vector.And(filter, vector.IDNotIn(keep))
	}
	_, err := s.DB.Delete(ctx, collection, filter)
	return err
}

// RowLimit returns the largest number of rows of one owner in a collection,
// skip_check_fetch_limit in lecture_ingestion or 10000.
func (s Store) RowLimit() int {
	if limit := s.Config.LectureIngestion.SkipCheckFetchLimit; limit > 0 {
		return limit
	}
	return 10000
}

// WriteConfirmed writes the objects and returns an error unless all of them can
// be read by their ID afterwards.
func (s Store) WriteConfirmed(ctx context.Context, collection string, objects []vector.Object) error {
	if err := s.DB.Write(ctx, collection, objects); err != nil {
		return err
	}
	written := make([]vector.Hit, len(objects))
	for i, object := range objects {
		written[i].ID = object.ID
	}
	confirmed, err := s.DB.ConfirmStored(ctx, collection, written, s.Config.LectureIngestion.CensusConfirmConcurrency)
	if err != nil {
		return err
	}
	if len(confirmed) != len(objects) {
		return fmt.Errorf("%s confirmed %d of %d object writes", collection, len(confirmed), len(objects))
	}
	return nil
}

package ingest

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/ls1intum/Pyris/internal/vector"
)

func (s *Service) checkIndexedWrites(ctx context.Context, collection string, key identity, objects []vector.Object) error {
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
		hits, err := s.db.Search(ctx, collection, vector.Query{
			Filter:     vector.And(s.scope(collection, key), vector.IDIn(objectIDs(written))),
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

func (s *Service) mutationRows(ctx context.Context, collection string, key identity, extra vector.Filter, properties []string) ([]vector.Hit, error) {
	rows, capped, err := s.ownedRows(ctx, collection, key, extra, s.scanLimit(), properties...)
	if err == nil && capped {
		err = fmt.Errorf("%s mutation reached the unit row limit", collection)
	}
	return rows, err
}

func (s *Service) scope(collection string, key identity) vector.Filter {
	return vector.And(key.filter(), s.db.InstanceFilter(collection, key.baseURL))
}

func (s *Service) ownedRows(ctx context.Context, collection string, key identity, extra vector.Filter, limit int, properties ...string) ([]vector.Hit, bool, error) {
	properties = append(slices.Clone(properties), "base_url")
	return s.scopedRows(ctx, collection, key.baseURL, vector.And(s.scope(collection, key), extra), limit, properties)
}

func (s *Service) scopedRows(ctx context.Context, collection, baseURL string, filter vector.Filter, limit int, properties []string) ([]vector.Hit, bool, error) {
	rows, err := s.db.Search(ctx, collection, vector.Query{Filter: filter, Limit: limit, Properties: properties})
	if err != nil {
		return nil, false, err
	}
	capped := len(rows) >= limit
	owned := slices.DeleteFunc(rows, func(row vector.Hit) bool {
		return row.Properties["base_url"] != baseURL
	})
	confirmed, err := s.db.Confirm(ctx, collection, owned, s.cfg.LectureIngestion.CensusConfirmConcurrency)
	return confirmed, capped, err
}

func (s *Service) purge(ctx context.Context, collection string, key identity, keep []string) error {
	filter := vector.And(key.filter(), vector.Equal("base_url_exact", key.baseURL))
	if !s.db.InstanceExact(collection) {
		// Word tokenization matches some other Artemis instance URLs. Even
		// while migrating, only delete UUIDs with the requested raw base URL.
		rows, capped, err := s.ownedRows(ctx, collection, key, vector.Filter{}, s.scanLimit())
		if err != nil {
			return err
		}
		if capped {
			return fmt.Errorf("%s purge hit the unit row limit", collection)
		}
		ids := make([]string, 0, len(rows))
		keepIDs := make(map[string]bool, len(keep))
		for _, id := range keep {
			keepIDs[id] = true
		}
		for _, row := range rows {
			if !keepIDs[row.ID] {
				ids = append(ids, row.ID)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		filter = vector.And(key.filter(), vector.IDIn(ids))
	} else if len(keep) > 0 {
		filter = vector.And(filter, vector.IDNotIn(keep))
	}
	_, err := s.db.Delete(ctx, collection, filter)
	return err
}

func (s *Service) scanLimit() int {
	if limit := s.cfg.LectureIngestion.SkipCheckFetchLimit; limit > 0 {
		return limit
	}
	return 10000
}

func (s *Service) writeAndConfirm(ctx context.Context, collection string, objects []vector.Object) error {
	if err := s.db.Write(ctx, collection, objects); err != nil {
		return err
	}
	ids := make([]vector.Hit, len(objects))
	for i, object := range objects {
		ids[i].ID = object.ID
	}
	confirmed, err := s.db.Confirm(ctx, collection, ids, s.cfg.LectureIngestion.CensusConfirmConcurrency)
	if err != nil {
		return err
	}
	if len(confirmed) != len(objects) {
		return fmt.Errorf("%s confirmed %d of %d object writes", collection, len(confirmed), len(objects))
	}
	return nil
}

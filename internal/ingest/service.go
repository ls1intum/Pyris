package ingest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/config"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	writeFailed = "VECTOR_STORE_WRITE_FAILED"
	purgeFailed = "STALE_CONTENT_DELETE_FAILED"
	auditFailed = "INGESTION_AUDIT_FAILED"
)

type models interface {
	Chat(context.Context, llm.ChatRequest) (llm.ChatResult, error)
	Embed(context.Context, llm.Role, []string, bool) ([][]float32, error)
	Transcribe(context.Context, string, string, string) (llm.Transcript, error)
}

type Service struct {
	cfg    *config.Config
	db     *vector.Client
	models models
	locks  keyedLocks
}

func New(cfg *config.Config, db *vector.Client, models *llm.Client) *Service {
	return &Service{cfg: cfg, db: db, models: models}
}

type identity struct {
	baseURL                     string
	courseID, lectureID, unitID int
	faq                         bool
}

func lectureIdentity(baseURL string, unit api.LectureUnitPageDTO) identity {
	return identity{baseURL: baseURL, courseID: unit.CourseId, lectureID: unit.LectureId, unitID: unit.LectureUnitId}
}

func faqIdentity(baseURL string, faq api.FaqDTO) identity {
	return identity{baseURL: baseURL, courseID: faq.CourseId, unitID: faq.FaqId, faq: true}
}

func (id identity) filter() vector.Filter {
	course := vector.Equal("course_id", id.courseID)
	if id.faq {
		return vector.And(course, vector.Equal("faq_id", id.unitID))
	}
	return vector.And(course, vector.Equal("lecture_id", id.lectureID), vector.Equal("lecture_unit_id", id.unitID))
}

func (id identity) ownedProperties() map[string]any {
	return map[string]any{
		"base_url": id.baseURL, "base_url_exact": id.baseURL,
		"course_id": id.courseID, "lecture_id": id.lectureID, "lecture_unit_id": id.unitID,
	}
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

func role(settings api.PipelineExecutionSettingsDTO, pipeline, name string) llm.Role {
	options := llm.Role{Pipeline: pipeline, Variant: "default", Name: name, Local: api.Value(settings.Selection) == "LOCAL_AI"}
	if pipeline == "lecture_unit_page_ingestion_pipeline" || pipeline == "faq_ingestion_pipeline" {
		if variant := api.Value(settings.Variant); variant != "" {
			options.Variant = variant
		}
	}
	return options
}

func stableFailure(ctx context.Context, code, message string, cause error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return callback.Failure(code, message, cause)
}

// keyedLocks serializes mutations for one unit or FAQ while allowing other
// units and expensive preparation for the same unit to proceed independently.
type keyedLocks struct {
	mu      sync.Mutex
	entries map[identity]*lockEntry
}

type lockEntry struct {
	users int
	token chan struct{}
}

func (l *keyedLocks) acquire(ctx context.Context, id identity) (func(), error) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[identity]*lockEntry)
	}
	entry := l.entries[id]
	if entry == nil {
		entry = &lockEntry{token: make(chan struct{}, 1)}
		l.entries[id] = entry
	}
	entry.users++
	l.mu.Unlock()

	free := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.entries, id)
		}
	}
	select {
	case <-ctx.Done():
		free()
		return nil, ctx.Err()
	case entry.token <- struct{}{}:
		release := func() {
			<-entry.token
			free()
		}
		if err := ctx.Err(); err != nil {
			release()
			return nil, err
		}
		return release, nil
	}
}

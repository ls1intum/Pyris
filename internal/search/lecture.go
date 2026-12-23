package search

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	lecturePipeline       = "lecture_retrieval_pipeline"
	segmentPipeline       = "lecture_unit_segment_retrieval_pipeline"
	transcriptionPipeline = "lecture_transcriptions_retrieval_pipeline"
	lectureBatch          = 10
	lectureTop            = 7
	lectureTranscriptRows = 25
	retrievalCeiling      = 10_000
)

func (s *Service) HasLectures(ctx context.Context, scope Scope) bool {
	hit, err := s.firstOwned(ctx, vector.LectureUnits, scope, unitKeys, nil)
	if err != nil {
		slog.WarnContext(ctx, "Lecture lookup failed; continuing without lecture retrieval", "error", err)
		return false
	}
	return hit != nil
}

func (s *Service) CourseMaterialLanguage(ctx context.Context, scope Scope) (string, error) {
	hit, err := s.firstOwned(ctx, vector.LectureUnits, scope, append([]string{"course_language"}, unitKeys...), nil)
	if err != nil || hit == nil {
		return "", err
	}
	return getString(hit.Properties, "course_language"), nil
}

func (s *Service) firstOwned(ctx context.Context, collection string, scope Scope, properties []string, accept func(vector.Hit) bool) (*vector.Hit, error) {
	if !scope.valid() {
		return nil, nil
	}
	query := vector.Query{Filter: s.scopeFilter(collection, scope), Properties: properties, Limit: 1}
	for query.Offset < retrievalCeiling {
		hits, err := s.db.Search(ctx, collection, query)
		if err != nil {
			return nil, err
		}
		for _, hit := range hits {
			if scope.matches(hit.Properties) && (accept == nil || accept(hit)) {
				return &hit, nil
			}
		}
		if len(hits) < query.Limit {
			break
		}
		query.Offset += len(hits)
		query.Limit = min(100, retrievalCeiling-query.Offset)
	}
	return nil, nil
}

func (s *Service) RetrieveLecture(ctx context.Context, scope Scope, query string, local bool) (LectureContent, error) {
	if !scope.valid() || strings.TrimSpace(query) == "" {
		return LectureContent{}, nil
	}
	now := time.Now()
	var unit *vector.Hit
	var transcription *vector.Hit
	group, lookupCtx := guard.WithContext(ctx)
	group.Go(func() error {
		hit, err := s.firstOwned(lookupCtx, vector.LectureUnits, scope, append([]string{"release_date"}, unitKeys...), func(hit vector.Hit) bool {
			return unitReleased(hit, now)
		})
		unit = hit
		return err
	})
	group.Go(func() error {
		hit, err := s.firstOwned(lookupCtx, vector.LectureTranscriptions, scope, unitKeys, nil)
		transcription = hit
		return err
	})
	if err := group.Wait(); err != nil || unit == nil {
		return LectureContent{}, err
	}
	hybrid := vector.Hybrid{Query: query}
	if !local || !s.cfg.LocalLectureKeywordOnly() {
		role := llm.Role{Pipeline: lecturePipeline, Name: "embedding", Local: local}
		if err := s.checkLectureEmbeddings(role); err != nil {
			return LectureContent{}, err
		}
		embedding, err := s.embedQuery(ctx, role, query, false)
		if err != nil {
			return LectureContent{}, err
		}
		hybrid.Vector, hybrid.Alpha = embedding, .9
	}
	cache := lectureMetadata{
		units:         make(map[unitKey]vector.Hit),
		slidePages:    make(map[pageKey][]vector.Hit),
		checkedSlides: make(map[pageKey]bool),
	}
	segments := recallLane{collection: vector.LectureUnitSegments, properties: segmentProperties, pipeline: segmentPipeline, summary: true}
	slides := recallLane{collection: vector.Lectures, properties: slideProperties, pipeline: lecturePipeline}
	transcripts := recallLane{collection: vector.LectureTranscriptions, properties: transcriptionProperties, pipeline: transcriptionPipeline}
	lanes := []*recallLane{&segments, &slides}
	if transcription != nil {
		lanes = append(lanes, &transcripts)
	}
	if err := s.recallLecture(ctx, scope, now, &cache, lanes, &hybrid); err != nil {
		return LectureContent{}, err
	}
	ranks, _ := guard.WithContext(ctx)
	for _, lane := range lanes {
		ranks.Go(func() error {
			lane.passages = s.rerankPassages(ctx, lane.pipeline, local, query, lane.passages, lane.summary)
			return ctx.Err()
		})
	}
	if err := ranks.Wait(); err != nil {
		return LectureContent{}, err
	}
	extraSlides, extraTranscripts, err := s.expandLectureSegments(ctx, scope, now, &cache, segments.passages, transcription != nil)
	if err != nil {
		return LectureContent{}, err
	}
	finalRanks, _ := guard.WithContext(ctx)
	finalRanks.Go(func() error {
		passages := mergePassages(slides.passages, extraSlides)
		slides.passages = s.rerankPassages(ctx, lecturePipeline, local, query, passages, false)
		return ctx.Err()
	})
	finalRanks.Go(func() error {
		passages := mergePassages(transcripts.passages, extraTranscripts)
		transcripts.passages = s.rerankPassages(ctx, lecturePipeline, local, query, passages, false)
		return ctx.Err()
	})
	if err := finalRanks.Wait(); err != nil {
		return LectureContent{}, err
	}
	return LectureContent{
		Segments: segments.passages, Transcriptions: transcripts.passages, PageChunks: slides.passages,
	}, nil
}

func (s *Service) checkLectureEmbeddings(role llm.Role) error {
	if role.Local {
		return nil // LocalLectureKeywordOnly has compared the model with the index.
	}
	shared, err := s.models.Resolve(role)
	if err != nil {
		return err
	}
	// All lecture collections reuse one query vector for the selected mode.
	for _, pipeline := range []string{segmentPipeline, transcriptionPipeline} {
		role.Pipeline = pipeline
		model, err := s.models.Resolve(role)
		if err != nil {
			return err
		}
		if model.Model != shared.Model {
			return fmt.Errorf("%s embedding %q differs from shared lecture embedding %q", pipeline, model.ID, shared.ID)
		}
	}
	return nil
}

type lectureMetadata struct {
	units         map[unitKey]vector.Hit
	slidePages    map[pageKey][]vector.Hit
	checkedSlides map[pageKey]bool
}

type recallLane struct {
	collection string
	properties []string
	pipeline   string
	summary    bool
	offset     int
	exhausted  bool
	seen       map[string]bool
	hits       []vector.Hit
	passages   []Passage
}

func (s *Service) recallLecture(ctx context.Context, scope Scope, now time.Time, cache *lectureMetadata, lanes []*recallLane, hybrid *vector.Hybrid) error {
	for _, lane := range lanes {
		lane.seen = make(map[string]bool)
	}
	for {
		group, searchCtx := guard.WithContext(ctx)
		active := false
		for _, lane := range lanes {
			lane.hits = nil
			if lane.exhausted {
				continue
			}
			active = true
			group.Go(func() error {
				query := vector.Query{
					Filter: s.scopeFilter(lane.collection, scope), Properties: lane.properties,
					Limit: min(lectureBatch, retrievalCeiling-lane.offset), Offset: lane.offset, Hybrid: hybrid,
				}
				hits, err := s.db.Search(searchCtx, lane.collection, query)
				if err != nil {
					return err
				}
				lane.offset += len(hits)
				for _, hit := range hits {
					if !lane.seen[hit.ID] {
						lane.seen[hit.ID] = true
						if scope.matches(hit.Properties) {
							lane.hits = append(lane.hits, hit)
						}
					}
				}
				lane.exhausted = len(hits) < query.Limit || lane.offset >= retrievalCeiling
				return nil
			})
		}
		if !active {
			return nil
		}
		if err := group.Wait(); err != nil {
			return err
		}
		allKeys := make(map[unitKey]bool)
		var trans []vector.Hit
		for _, lane := range lanes {
			maps.Copy(allKeys, collectUnitKeys(scope.BaseURL, lane.hits))
			if lane.collection == vector.LectureTranscriptions {
				trans = lane.hits
			}
		}
		if err := s.fillLectureMetadata(ctx, scope.BaseURL, cache, allKeys, trans); err != nil {
			return err
		}
		for _, lane := range lanes {
			for _, hit := range lane.hits {
				if passage, ok := cache.visiblePassage(hit, lane.collection, now); ok {
					lane.passages = append(lane.passages, passage)
				}
				if len(lane.passages) == lectureBatch {
					lane.exhausted = true
					break
				}
			}
		}
	}
}

func (s *Service) fillLectureMetadata(ctx context.Context, baseURL string, cache *lectureMetadata, keys map[unitKey]bool, transcripts []vector.Hit) error {
	unitsNeeded := make(map[unitKey]bool)
	for key := range keys {
		if _, found := cache.units[key]; !found {
			unitsNeeded[key] = true
		}
	}
	slidesNeeded := make(map[pageKey]bool)
	for _, hit := range transcripts {
		page := getInt(hit.Properties, "page_number")
		key, ok := unitFor(hit)
		if ok && key.baseURL == baseURL && page != nil && *page > 0 {
			if position := (pageKey{key, *page}); !cache.checkedSlides[position] {
				slidesNeeded[position] = true
			}
		}
	}
	group, fetchCtx := guard.WithContext(ctx)
	group.Go(func() error {
		units, err := s.unitMetadata(fetchCtx, baseURL, unitsNeeded, unitProperties)
		for key := range unitsNeeded {
			cache.units[key] = units[key]
		}
		return err
	})
	group.Go(func() error {
		slides, err := s.slidesByDisplayPage(fetchCtx, baseURL, slidesNeeded)
		maps.Copy(cache.slidePages, slides)
		maps.Copy(cache.checkedSlides, slidesNeeded)
		return err
	})
	return group.Wait()
}

func (c *lectureMetadata) visiblePassage(hit vector.Hit, collection string, now time.Time) (Passage, bool) {
	key, hasKey := unitFor(hit)
	unit := c.units[key]
	if !hasKey || unit.ID == "" || !unitReleased(unit, now) {
		return Passage{}, false
	}
	if collection == vector.LectureTranscriptions {
		page := getInt(hit.Properties, "page_number")
		if page == nil || !transcriptionVisible(hit, unit, c.slidePages[pageKey{key, *page}], now) {
			return Passage{}, false
		}
	} else if !slideVisible(hit, now) {
		return Passage{}, false
	}
	return passageFromHit(hit, unit, key, collection), true
}

func (s *Service) rerankPassages(ctx context.Context, pipeline string, local bool, query string, docs []Passage, summary bool) []Passage {
	text := func(doc Passage) string {
		if summary {
			return doc.Summary
		}
		return doc.Text
	}
	// A row without text tells the model nothing, but it could take one of the
	// few places in the result.
	docs = slices.DeleteFunc(docs, func(doc Passage) bool { return text(doc) == "" })
	limit := min(lectureTop, len(docs))
	if limit == 0 {
		return docs
	}
	role := llm.Role{Pipeline: pipeline, Name: "reranker", Local: local}
	model, err := s.models.Resolve(role)
	if err != nil {
		return docs[:limit]
	}
	s.rerankMu.Lock()
	coolingDown := time.Now().Before(s.rerankFailures[model.ID])
	s.rerankMu.Unlock()
	if coolingDown {
		return docs[:limit]
	}

	texts := make([]string, len(docs))
	for i, doc := range docs {
		texts[i] = text(doc)
	}
	ranks, err := s.models.Rerank(ctx, role, query, texts, limit)
	if err != nil {
		if ctx.Err() == nil {
			s.rerankMu.Lock()
			if s.rerankFailures == nil {
				s.rerankFailures = make(map[string]time.Time)
			}
			s.rerankFailures[model.ID] = time.Now().Add(time.Minute)
			s.rerankMu.Unlock()
			slog.WarnContext(ctx, "Lecture reranker unavailable; using retrieval order", "model", model.ID, "error", err)
		}
		return docs[:limit]
	}
	ordered := make([]Passage, 0, limit)
	seen := make(map[int]bool, limit)
	for _, rank := range ranks {
		if rank.Index >= 0 && rank.Index < len(docs) && !seen[rank.Index] {
			seen[rank.Index] = true
			ordered = append(ordered, docs[rank.Index])
			if len(ordered) == limit {
				break
			}
		}
	}
	return ordered
}

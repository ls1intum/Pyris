package search

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/vector"
)

const (
	lecturePipeline          = "lecture_retrieval_pipeline"
	segmentPipeline          = "lecture_unit_segment_retrieval_pipeline"
	transcriptionPipeline    = "lecture_transcriptions_retrieval_pipeline"
	passagesPerCollection    = 10
	maxRerankedPassages      = 7
	maxTranscriptRowsPerPage = 25
)

func (s *Service) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	if !scope.Valid() || strings.TrimSpace(query) == "" {
		return material.LectureContent{}, nil
	}
	now := time.Now()
	var releasedUnit *vector.Hit
	var anyTranscription *vector.Hit
	group, lookupCtx := guard.WithContext(ctx)
	group.Go(func() error {
		hit, err := s.firstRow(lookupCtx, vector.LectureUnits, scope, append([]string{"release_date"}, material.UnitKeyProperties...), func(hit vector.Hit) bool {
			return material.UnitReleased(hit, now)
		})
		releasedUnit = hit
		return err
	})
	group.Go(func() error {
		hit, err := s.firstRow(lookupCtx, vector.LectureTranscriptions, scope, material.UnitKeyProperties, nil)
		anyTranscription = hit
		return err
	})
	if err := group.Wait(); err != nil || releasedUnit == nil {
		return material.LectureContent{}, err
	}
	question := vector.Hybrid{Query: query}
	if !local || !s.cfg.LocalLectureSearchUsesKeywordsOnly() {
		role := llm.Role{Pipeline: lecturePipeline, Name: "embedding", Local: local}
		if err := s.checkLectureEmbeddings(role); err != nil {
			return material.LectureContent{}, err
		}
		embedding, err := s.embedQuery(ctx, role, query, false)
		if err != nil {
			return material.LectureContent{}, err
		}
		question.Vector, question.Alpha = embedding, .9
	}
	cache := unitCache{
		units:         make(map[material.UnitKey]vector.Hit),
		slidePages:    make(map[material.PageKey][]vector.Hit),
		checkedSlides: make(map[material.PageKey]bool),
	}
	segments := collectionSearch{collection: vector.LectureUnitSegments, properties: material.SegmentProperties, pipeline: segmentPipeline, summary: true}
	slides := collectionSearch{collection: vector.Lectures, properties: material.SlideProperties, pipeline: lecturePipeline}
	transcripts := collectionSearch{collection: vector.LectureTranscriptions, properties: material.TranscriptionProperties, pipeline: transcriptionPipeline}
	searches := []*collectionSearch{&segments, &slides}
	if anyTranscription != nil {
		searches = append(searches, &transcripts)
	}
	if err := s.searchLectureCollections(ctx, scope, now, &cache, searches, &question); err != nil {
		return material.LectureContent{}, err
	}
	ranks, _ := guard.WithContext(ctx)
	for _, search := range searches {
		ranks.Go(func() error {
			search.passages = s.rerankPassages(ctx, search.pipeline, local, query, search.passages, search.summary)
			return ctx.Err()
		})
	}
	if err := ranks.Wait(); err != nil {
		return material.LectureContent{}, err
	}
	extraSlides, extraTranscripts, err := s.sourcesOfSummaries(ctx, scope, now, &cache, segments.passages, anyTranscription != nil)
	if err != nil {
		return material.LectureContent{}, err
	}
	finalRanks, _ := guard.WithContext(ctx)
	finalRanks.Go(func() error {
		passages := material.MergePassages(slides.passages, extraSlides)
		slides.passages = s.rerankPassages(ctx, lecturePipeline, local, query, passages, false)
		return ctx.Err()
	})
	finalRanks.Go(func() error {
		passages := material.MergePassages(transcripts.passages, extraTranscripts)
		transcripts.passages = s.rerankPassages(ctx, lecturePipeline, local, query, passages, false)
		return ctx.Err()
	})
	if err := finalRanks.Wait(); err != nil {
		return material.LectureContent{}, err
	}
	return material.LectureContent{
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

type collectionSearch struct {
	collection string
	properties []string
	pipeline   string
	summary    bool
	offset     int
	exhausted  bool
	seen       map[string]bool
	hits       []vector.Hit
	passages   []material.Passage
}

func (s *Service) searchLectureCollections(ctx context.Context, scope material.Scope, now time.Time, cache *unitCache, searches []*collectionSearch, question *vector.Hybrid) error {
	for _, search := range searches {
		search.seen = make(map[string]bool)
	}
	for {
		group, searchCtx := guard.WithContext(ctx)
		isSearching := false
		for _, search := range searches {
			search.hits = nil
			if search.exhausted {
				continue
			}
			isSearching = true
			group.Go(func() error {
				query := vector.Query{
					Filter: s.scopeFilter(search.collection, scope), Properties: search.properties,
					Limit: min(passagesPerCollection, maxSearchRows-search.offset), Offset: search.offset, Hybrid: question,
				}
				hits, err := s.db.Search(searchCtx, search.collection, query)
				if err != nil {
					return err
				}
				search.offset += len(hits)
				for _, hit := range hits {
					if !search.seen[hit.ID] {
						search.seen[hit.ID] = true
						if scope.Matches(hit.Properties) {
							search.hits = append(search.hits, hit)
						}
					}
				}
				search.exhausted = len(hits) < query.Limit || search.offset >= maxSearchRows
				return nil
			})
		}
		if !isSearching {
			return nil
		}
		if err := group.Wait(); err != nil {
			return err
		}
		units := make(map[material.UnitKey]bool)
		var transcriptHits []vector.Hit
		for _, search := range searches {
			maps.Copy(units, material.UnitsOf(scope.BaseURL, search.hits))
			if search.collection == vector.LectureTranscriptions {
				transcriptHits = search.hits
			}
		}
		if err := s.loadUnits(ctx, scope.BaseURL, cache, units, transcriptHits); err != nil {
			return err
		}
		for _, search := range searches {
			for _, hit := range search.hits {
				if passage, ok := cache.visiblePassage(hit, search.collection, now); ok {
					search.passages = append(search.passages, passage)
				}
				if len(search.passages) == passagesPerCollection {
					search.exhausted = true
					break
				}
			}
		}
	}
}

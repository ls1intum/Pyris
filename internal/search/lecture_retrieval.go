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
	lecturePipeline       = "lecture_retrieval_pipeline"
	segmentPipeline       = "lecture_unit_segment_retrieval_pipeline"
	transcriptionPipeline = "lecture_transcriptions_retrieval_pipeline"
	lectureBatch          = 10
	lectureTop            = 7
	lectureTranscriptRows = 25
)

func (s *Service) RetrieveLecture(ctx context.Context, scope material.Scope, query string, local bool) (material.LectureContent, error) {
	if !scope.Valid() || strings.TrimSpace(query) == "" {
		return material.LectureContent{}, nil
	}
	now := time.Now()
	var unit *vector.Hit
	var transcription *vector.Hit
	group, lookupCtx := guard.WithContext(ctx)
	group.Go(func() error {
		hit, err := s.firstOwned(lookupCtx, vector.LectureUnits, scope, append([]string{"release_date"}, material.UnitKeyProperties...), func(hit vector.Hit) bool {
			return material.UnitReleased(hit, now)
		})
		unit = hit
		return err
	})
	group.Go(func() error {
		hit, err := s.firstOwned(lookupCtx, vector.LectureTranscriptions, scope, material.UnitKeyProperties, nil)
		transcription = hit
		return err
	})
	if err := group.Wait(); err != nil || unit == nil {
		return material.LectureContent{}, err
	}
	hybrid := vector.Hybrid{Query: query}
	if !local || !s.cfg.LocalLectureKeywordOnly() {
		role := llm.Role{Pipeline: lecturePipeline, Name: "embedding", Local: local}
		if err := s.checkLectureEmbeddings(role); err != nil {
			return material.LectureContent{}, err
		}
		embedding, err := s.embedQuery(ctx, role, query, false)
		if err != nil {
			return material.LectureContent{}, err
		}
		hybrid.Vector, hybrid.Alpha = embedding, .9
	}
	cache := lectureMetadata{
		units:         make(map[material.UnitKey]vector.Hit),
		slidePages:    make(map[material.PageKey][]vector.Hit),
		checkedSlides: make(map[material.PageKey]bool),
	}
	segments := recallLane{collection: vector.LectureUnitSegments, properties: material.SegmentProperties, pipeline: segmentPipeline, summary: true}
	slides := recallLane{collection: vector.Lectures, properties: material.SlideProperties, pipeline: lecturePipeline}
	transcripts := recallLane{collection: vector.LectureTranscriptions, properties: material.TranscriptionProperties, pipeline: transcriptionPipeline}
	lanes := []*recallLane{&segments, &slides}
	if transcription != nil {
		lanes = append(lanes, &transcripts)
	}
	if err := s.recallLecture(ctx, scope, now, &cache, lanes, &hybrid); err != nil {
		return material.LectureContent{}, err
	}
	ranks, _ := guard.WithContext(ctx)
	for _, lane := range lanes {
		ranks.Go(func() error {
			lane.passages = s.rerankPassages(ctx, lane.pipeline, local, query, lane.passages, lane.summary)
			return ctx.Err()
		})
	}
	if err := ranks.Wait(); err != nil {
		return material.LectureContent{}, err
	}
	extraSlides, extraTranscripts, err := s.expandLectureSegments(ctx, scope, now, &cache, segments.passages, transcription != nil)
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

type recallLane struct {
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

func (s *Service) recallLecture(ctx context.Context, scope material.Scope, now time.Time, cache *lectureMetadata, lanes []*recallLane, hybrid *vector.Hybrid) error {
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
						if scope.Matches(hit.Properties) {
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
		allKeys := make(map[material.UnitKey]bool)
		var trans []vector.Hit
		for _, lane := range lanes {
			maps.Copy(allKeys, material.UnitsOf(scope.BaseURL, lane.hits))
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

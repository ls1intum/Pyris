package slides

// This file contains the result of the preparation.

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
)

// PipelineVersion is stored with every unit. Artemis repeats a unit with a low
// quality once for each version. Increase it if a change of prompts, models or
// chunking gives better results for the same PDF.
const PipelineVersion = 1

// Plan is the result of [Preparer.Prepare]. The rows are in the embedded
// Replacement.
type Plan struct {
	courseindex.Replacement
	// HasPDF is true if the unit has a PDF. Language and DisplayNumbers are
	// empty without one.
	HasPDF bool
	// Language is the language of the course, as Artemis has sent it or as it
	// was detected.
	Language string
	// DisplayNumbers contains the printed number of each page, or -1.
	DisplayNumbers []int
	// ChunkCounts contains the number of chunks of each page. It is nil if the
	// counts that are stored with the unit still apply.
	ChunkCounts map[int]int
	// qualityScore is the share of good pages, from 0 to 1. It is nil if the
	// pages were not rated.
	qualityScore *float64
	// qualityFlags name the other pages.
	qualityFlags []string
	// assessed is true if this run has rated the pages. Only then, the unit
	// gets the current [PipelineVersion].
	assessed bool
}

// assess rates the pages and counts their chunks.
func (p *Plan) assess(chunksByPage map[int][]string) {
	score, flags := assessPages(chunksByPage)
	p.assessed, p.qualityScore, p.qualityFlags = true, &score, flags
	p.ChunkCounts = make(map[int]int, len(chunksByPage))
	for page, chunks := range chunksByPage {
		p.ChunkCounts[page] = len(chunks)
	}
}

// SetUnitProperties writes what is known about the pages to the properties of
// the unit. Properties that this run did not determine are not changed.
func (p *Plan) SetUnitProperties(properties map[string]any) error {
	if p.assessed {
		properties["ingestion_pipeline_version"] = PipelineVersion
	}
	if p.ChunkCounts != nil {
		chunkCounts, err := json.Marshal(p.ChunkCounts)
		if err != nil {
			return err
		}
		properties["expected_chunk_counts"] = string(chunkCounts)
	}
	if !p.HasPDF {
		properties["quality_score"], properties["quality_flags"] = nil, nil
	} else if p.qualityScore != nil {
		flags, err := json.Marshal(p.qualityFlags)
		if err != nil {
			return err
		}
		properties["quality_score"], properties["quality_flags"] = *p.qualityScore, string(flags)
	}
	return nil
}

// ParseChunkCounts reads the property expected_chunk_counts of a unit: the
// number of chunks for each page. The second result is false if it is missing
// or invalid.
func ParseChunkCounts(raw any) (map[int]int, bool) {
	serialized, ok := raw.(string)
	if !ok {
		return nil, false
	}
	var counts map[int]int
	if err := json.Unmarshal([]byte(serialized), &counts); err != nil || counts == nil {
		return nil, false
	}
	for page, count := range counts {
		if page < 1 || count < 1 {
			return nil, false
		}
	}
	return counts, true
}

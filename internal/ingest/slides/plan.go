package slides

import (
	"encoding/json"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
)

const PipelineVersion = 1

type Plan struct {
	courseindex.Replacement
	HasPDF         bool
	Language       string
	DisplayNumbers []int
	ChunkCounts    map[int]int
	qualityScore   *float64
	qualityFlags   []string
	assessed       bool
}

// assess records what the unit has to know about its pages.
func (p *Plan) assess(chunksByPage map[int][]string) {
	score, flags := assessPages(chunksByPage)
	p.assessed, p.qualityScore, p.qualityFlags = true, &score, flags
	p.ChunkCounts = make(map[int]int, len(chunksByPage))
	for page, chunks := range chunksByPage {
		p.ChunkCounts[page] = len(chunks)
	}
}

// describe adds what this run found out about the pages to the unit record.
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

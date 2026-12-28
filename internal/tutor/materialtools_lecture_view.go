package tutor

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type lectureView struct {
	pages        []material.SlidePosition
	timestamps   []material.VideoPosition
	combined     *api.CombinedViewContextDTO
	combinedUnit int
	moved        bool
	blocks       []string
}

func parseLectureView(contexts []api.ChatPipelineExecutionDTO_Context_Item) lectureView {
	var view lectureView
	add := func(slides *api.SlidesContextDTO, video *api.VideoContextDTO) {
		if slides != nil {
			view.pages = append(view.pages, material.SlidePosition{LectureUnitID: slides.LectureUnitId, Page: slides.Page})
		}
		if video != nil {
			view.timestamps = append(view.timestamps, material.VideoPosition{LectureUnitID: video.LectureUnitId, Timestamp: video.Timestamp})
		}
	}
	for _, ctx := range contexts {
		raw, _ := ctx.MarshalJSON()
		var tag struct{ Type string }
		_ = json.Unmarshal(raw, &tag)
		switch tag.Type {
		case "slides":
			if slides, err := ctx.AsSlidesContextDTO(); err == nil {
				add(&slides, nil)
			}
		case "video":
			if video, err := ctx.AsVideoContextDTO(); err == nil {
				add(nil, &video)
			}
		case "combinedView":
			if combined, err := ctx.AsCombinedViewContextDTO(); err == nil {
				if view.combined == nil {
					view.combined = &combined
					switch {
					case combined.Slides != nil:
						view.combinedUnit = combined.Slides.LectureUnitId
					case combined.Video != nil:
						view.combinedUnit = combined.Video.LectureUnitId
					}
				}
				add(combined.Slides, combined.Video)
			}
		}
	}
	return view
}

func (v *lectureView) buildPositions(content material.LectureContent, citations *citation.Registry) []string {
	var positions []string
	pageChunks := make(map[material.SlidePosition][]material.Passage)
	for _, chunk := range content.PageChunks {
		if chunk.PageNumber != nil {
			key := material.SlidePosition{LectureUnitID: chunk.LectureUnitID, Page: *chunk.PageNumber}
			pageChunks[key] = append(pageChunks[key], chunk)
		}
	}
	for _, page := range v.pages {
		chunks := pageChunks[page]
		if len(chunks) == 0 {
			continue
		}
		label := "an unnumbered page"
		first := chunks[0]
		if printed := first.DisplayPageNumber; printed != nil && *printed > 0 {
			label = fmt.Sprintf("page %d", *printed)
		}
		position := fmt.Sprintf("The student is currently viewing %s of the lecture slides of the lecture unit %s (lecture unit ID: %d).",
			label, first.LectureUnitName, page.LectureUnitID)
		var rendered []string
		for _, chunk := range chunks {
			rendered = append(rendered, citation.SourceIDLine(citations.RegisterPageChunk(chunk))+citation.Frame(chunk.Text))
		}
		positions = append(positions, position)
		v.blocks = append(v.blocks, position+" The content of this slide:\n---\n"+strings.Join(rendered, "\n")+"\n---")
	}

	for _, timestamp := range v.timestamps {
		var rendered []string
		var name string
		for _, segment := range content.Transcriptions {
			if segment.LectureUnitID != timestamp.LectureUnitID || !segmentContains(segment, timestamp.Timestamp) {
				continue
			}
			name = segment.LectureUnitName
			rendered = append(rendered, citation.SourceIDLine(citations.RegisterTranscription(segment))+citation.Frame(segment.Text))
		}
		if len(rendered) == 0 {
			continue
		}
		seconds := strconv.FormatFloat(timestamp.Timestamp, 'g', -1, 64)
		if !strings.ContainsAny(seconds, ".e") {
			seconds += ".0"
		}
		position := fmt.Sprintf("The student is currently at %s seconds in the lecture video of the lecture unit %s (lecture unit ID: %d).",
			seconds, name, timestamp.LectureUnitID)
		positions = append(positions, position)
		v.blocks = append(v.blocks, position+" The transcript at this point:\n---\n"+strings.Join(rendered, "\n")+"\n---")
	}
	return positions
}

func (v *lectureView) currentPositionTool() tool {
	const name = "read_students_current_position"
	return noArgTool(name, describeTool(name), func() any {
		switch {
		case v.moved:
			return "You already moved the student's view in this answer, so the position this tool described is no longer the one they are looking at. What you pointed them to is what they see now. Use the lecture content retrieval tool for anything else."
		case len(v.blocks) == 0:
			return "The material at the student's current position is not available, so there is nothing to read here. Use the lecture content retrieval tool instead."
		default:
			return strings.Join(v.blocks, "\n\n")
		}
	})
}

package materialtools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

type LectureView struct {
	Slides         []material.SlidePosition
	Videos         []material.VideoPosition
	Combined       *api.CombinedViewContextDTO
	CombinedUnitID int
	wasMoved       bool
	Contents       []string
}

func ParseLectureView(contexts []api.ChatPipelineExecutionDTO_Context_Item) LectureView {
	var view LectureView
	add := func(slides *api.SlidesContextDTO, video *api.VideoContextDTO) {
		if slides != nil {
			view.Slides = append(view.Slides, material.SlidePosition{LectureUnitID: slides.LectureUnitId, Page: slides.Page})
		}
		if video != nil {
			view.Videos = append(view.Videos, material.VideoPosition{LectureUnitID: video.LectureUnitId, Timestamp: video.Timestamp})
		}
	}
	for _, item := range contexts {
		raw, _ := item.MarshalJSON()
		var header struct{ Type string }
		_ = json.Unmarshal(raw, &header)
		switch header.Type {
		case "slides":
			if slides, err := item.AsSlidesContextDTO(); err == nil {
				add(&slides, nil)
			}
		case "video":
			if video, err := item.AsVideoContextDTO(); err == nil {
				add(nil, &video)
			}
		case "combinedView":
			if combined, err := item.AsCombinedViewContextDTO(); err == nil {
				if view.Combined == nil {
					view.Combined = &combined
					switch {
					case combined.Slides != nil:
						view.CombinedUnitID = combined.Slides.LectureUnitId
					case combined.Video != nil:
						view.CombinedUnitID = combined.Video.LectureUnitId
					}
				}
				add(combined.Slides, combined.Video)
			}
		}
	}
	return view
}

func (v *LectureView) DescribePositions(content material.LectureContent, registry *citation.Registry) []string {
	var sentences []string
	pageChunks := make(map[material.SlidePosition][]material.Passage)
	for _, chunk := range content.PageChunks {
		if chunk.PageNumber != nil {
			key := material.SlidePosition{LectureUnitID: chunk.LectureUnitID, Page: *chunk.PageNumber}
			pageChunks[key] = append(pageChunks[key], chunk)
		}
	}
	for _, slide := range v.Slides {
		chunks := pageChunks[slide]
		if len(chunks) == 0 {
			continue
		}
		label := "an unnumbered page"
		first := chunks[0]
		if printed := first.DisplayPageNumber; printed != nil && *printed > 0 {
			label = fmt.Sprintf("page %d", *printed)
		}
		sentence := fmt.Sprintf("The student is currently viewing %s of the lecture slides of the lecture unit %s (lecture unit ID: %d).",
			label, first.LectureUnitName, slide.LectureUnitID)
		var rendered []string
		for _, chunk := range chunks {
			rendered = append(rendered, citation.SourceIDLine(registry.RegisterPageChunk(chunk))+citation.Frame(chunk.Text))
		}
		sentences = append(sentences, sentence)
		v.Contents = append(v.Contents, sentence+" The content of this slide:\n---\n"+strings.Join(rendered, "\n")+"\n---")
	}

	for _, video := range v.Videos {
		var rendered []string
		var unitName string
		for _, segment := range content.Transcriptions {
			if segment.LectureUnitID != video.LectureUnitID || !segmentContains(segment, video.Timestamp) {
				continue
			}
			unitName = segment.LectureUnitName
			rendered = append(rendered, citation.SourceIDLine(registry.RegisterTranscription(segment))+citation.Frame(segment.Text))
		}
		if len(rendered) == 0 {
			continue
		}
		sentence := fmt.Sprintf("The student is currently at %s seconds in the lecture video of the lecture unit %s (lecture unit ID: %d).",
			pythontext.Float(video.Timestamp), unitName, video.LectureUnitID)
		sentences = append(sentences, sentence)
		v.Contents = append(v.Contents, sentence+" The transcript at this point:\n---\n"+strings.Join(rendered, "\n")+"\n---")
	}
	return sentences
}

func (v *LectureView) CurrentPosition() agent.Tool {
	const name = "read_students_current_position"
	return agent.ToolWithoutArguments(name, prompts.ToolDescription(name), func() any {
		switch {
		case v.wasMoved:
			return "You already moved the student's view in this answer, so the position this tool described is no longer the one they are looking at. What you pointed them to is what they see now. Use the lecture content retrieval tool for anything else."
		case len(v.Contents) == 0:
			return "The material at the student's current position is not available, so there is nothing to read here. Use the lecture content retrieval tool instead."
		default:
			return strings.Join(v.Contents, "\n\n")
		}
	})
}

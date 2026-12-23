package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/search"
)

type materialTools struct {
	run          *run
	scope        func() search.Scope
	citations    *search.CitationRegistry
	content      search.LectureContent
	searches     int
	allowLecture bool
	allowFAQ     bool
	language     string
}

func (r *run) materialAvailability(ctx context.Context, scope search.Scope) (lectures, faqs bool) {
	var queries guard.WaitGroup
	queries.Go(ctx, func() { lectures = r.svc.retrieval.HasLectures(ctx, scope) })
	queries.Go(ctx, func() { faqs = r.svc.retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return lectures, faqs
}

func (m *materialTools) clear() {
	m.searches = 0
	m.content = search.LectureContent{}
}

func (m *materialTools) lectureTool() tool {
	const name = "lecture_content_retrieval"
	language := "in the language of the course material"
	if m.language != "" {
		language = "in " + m.language + ", the language of the course material"
	}
	const limit = 3
	description := strings.NewReplacer("{language}", language, "{limit}", strconv.Itoa(limit)).Replace(describeTool(name))
	return tool{
		name: name, description: description, parameters: []toolParameter{{name: "query", kind: "string"}},
		invoke: func(ctx context.Context, args toolArguments) (any, error) {
			query := args.text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the concept or question you need from the lecture material.", nil
			}
			if m.searches >= limit {
				return "You already searched 3 times for this lecture. Answer with the material you have, and say what it does not cover.", nil
			}
			content, err := m.run.svc.retrieval.RetrieveLecture(ctx, m.scope(), query, m.run.local())
			if err != nil {
				return nil, err
			}
			m.content = search.MergeLectureContent(m.content, content)
			m.searches++
			return search.FormatLectureContent(content, m.citations), nil
		},
	}
}

func (m *materialTools) faqTool() tool {
	const name = "faq_content_retrieval"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{{name: "query", kind: "string"}},
		invoke: func(ctx context.Context, args toolArguments) (any, error) {
			query := args.text("query")
			if strings.TrimSpace(query) == "" {
				return "Write a search query: name the question you need answered from the course FAQ.", nil
			}
			faqs, err := m.run.svc.retrieval.RetrieveFAQs(ctx, m.scope(), query, 10, 0.9, m.run.local())
			if err != nil {
				return nil, err
			}
			return search.FormatFAQs(faqs, m.citations), nil
		},
	}
}

type lectureView struct {
	pages        []search.ContextPage
	timestamps   []search.ContextTimestamp
	combined     *api.CombinedViewContextDTO
	combinedUnit int
	moved        bool
	blocks       []string
}

func parseLectureView(contexts []api.ChatPipelineExecutionDTO_Context_Item) lectureView {
	var view lectureView
	add := func(slides *api.SlidesContextDTO, video *api.VideoContextDTO) {
		if slides != nil {
			view.pages = append(view.pages, search.ContextPage{LectureUnitID: slides.LectureUnitId, Page: slides.Page})
		}
		if video != nil {
			view.timestamps = append(view.timestamps, search.ContextTimestamp{LectureUnitID: video.LectureUnitId, Timestamp: video.Timestamp})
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

func (v *lectureView) buildPositions(content search.LectureContent, citations *search.CitationRegistry) []string {
	var positions []string
	pageChunks := make(map[search.ContextPage][]search.Passage)
	for _, chunk := range content.PageChunks {
		if chunk.PageNumber != nil {
			key := search.ContextPage{LectureUnitID: chunk.LectureUnitID, Page: *chunk.PageNumber}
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
			rendered = append(rendered, search.SourceIDLine(citations.RegisterPageChunk(chunk))+search.FramedContent(chunk.Text))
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
			rendered = append(rendered, search.SourceIDLine(citations.RegisterTranscription(segment))+search.FramedContent(segment.Text))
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

func (v *lectureView) pointOutTool(material *materialTools) tool {
	const name = "point_out_relevant_lecture_position"
	return tool{
		name: name, description: describeTool(name), parameters: []toolParameter{
			{name: "page", kind: "integer", optional: true}, {name: "timestamp", kind: "number", optional: true},
		},
		invoke: func(_ context.Context, args toolArguments) (any, error) {
			return v.pointOut(material, args.optionalInt("page"), args.optionalNumber("timestamp")), nil
		},
	}
}

func segmentContains(p search.Passage, timestamp float64) bool {
	return p.SegmentStartTime <= timestamp && timestamp < p.SegmentEndTime
}

func (v *lectureView) pointOut(material *materialTools, page *int, timestamp *float64) string {
	switch {
	case v.moved:
		return "You already moved the student's view in this answer, and only one point-out per answer is allowed. Describe any further positions in your text instead."
	case page == nil && timestamp == nil:
		return "Nothing to point to. Pass a slide page and/or a video timestamp taken from the retrieved lecture results."
	case material.searches == 0:
		return "No lecture content has been retrieved yet, so there is nothing to point to. Call the lecture content retrieval tool first, then point the student to a page or timestamp from its results."
	}
	params := pointOutParameters{LectureUnitID: v.combinedUnit}
	var problems []string
	if page != nil {
		passage, found := findPointOutPage(material.content, v.combinedUnit, *page)
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("slide page %d is not among the retrieved results for the lecture unit the student is viewing", *page))
		case v.combined.Slides == nil || v.combined.Slides.Page != *page:
			params.Page = page
			if printed := passage.DisplayPageNumber; printed != nil && *printed > 0 {
				params.DisplayPage = printed
			}
		}
	}
	if timestamp != nil {
		found := slices.ContainsFunc(material.content.Transcriptions, func(segment search.Passage) bool {
			return segment.LectureUnitID == v.combinedUnit && segmentContains(segment, *timestamp)
		})
		switch {
		case !found:
			problems = append(problems, fmt.Sprintf("the video timestamp %gs does not fall within any retrieved video segment of the lecture unit the student is viewing", *timestamp))
		case v.combined.Video == nil || math.Abs(v.combined.Video.Timestamp-*timestamp) > 0.5:
			params.Timestamp = timestamp
		}
	}
	if len(problems) != 0 {
		reason := strings.Join(problems, " and ")
		return strings.ToUpper(reason[:1]) + reason[1:] + ", so the student's view was not moved. Point only to a page or timestamp that appears in the retrieved results."
	}
	if params.Page == nil && params.Timestamp == nil {
		return "The student is already looking at that position, so their view was not moved. Refer to it naturally in your answer."
	}
	applied, err := material.run.reporter.Command(callback.Fields{"type": "pointOut", "parameters": params})
	if err != nil || !applied {
		return "The student's view could not be moved (they may have left the combined view). Do not tell the student you moved their view."
	}
	v.moved = true
	var shown []string
	if params.Page != nil {
		shown = append(shown, "the requested slide page")
	}
	if params.Timestamp != nil {
		shown = append(shown, fmt.Sprintf("the video at %.0f seconds", *params.Timestamp))
	}
	return "You brought up " + strings.Join(shown, " and ") + " on the student's screen. This is what the student sees now, " +
		"so any earlier description of their current position is out of date. Refer to what " +
		"you just opened naturally in your answer (e.g. \"as you can see on the slide I just opened ...\")."
}

func findPointOutPage(content search.LectureContent, unit, page int) (search.Passage, bool) {
	for _, passages := range [][]search.Passage{content.PageChunks, content.Segments} {
		for _, passage := range passages {
			if passage.LectureUnitID == unit && passage.PageNumber != nil && *passage.PageNumber == page {
				return passage, true
			}
		}
	}
	return search.Passage{}, false
}

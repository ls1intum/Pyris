package authoring

// This file suggests competencies.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

// competencyBilling is the name under which Artemis books the cost.
const competencyBilling = "IRIS_COMPETENCY_GENERATION"

// ExtractCompetencies returns competencies for the description of a course in
// the field result. The request limits their number, which is 10 by default,
// and the levels of the taxonomy. Competencies that the course already has are
// part of the prompt, so that the model does not repeat them.
func (s *Service) ExtractCompetencies(ctx context.Context, request api.CompetencyExtractionPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Reporter: reporter, Settings: request.Execution.Settings}
	maxCount := 10
	if request.MaxN != nil {
		maxCount = *request.MaxN
	}
	taxonomyOptions := api.Value(request.TaxonomyOptions)
	if request.CourseDescription == "" || len(taxonomyOptions) == 0 || maxCount <= 0 {
		return run.Failed(ctx, "Fatal error.", errors.New("course description, taxonomy options and a positive maxN are required"))
	}
	taxonomies := make([]string, len(taxonomyOptions))
	for i, taxonomy := range taxonomyOptions {
		taxonomies[i] = string(taxonomy)
	}
	var current string
	if competencies := api.Value(request.CurrentCompetencies); len(competencies) > 0 {
		lines := make([]string, len(competencies))
		for i, competency := range competencies {
			lines[i] = fmt.Sprintf("{\n    \"title\": %s,\n    \"description\": %s,\n    \"taxonomy\": %s\n}",
				modeltext.JSON(competency.Title), modeltext.JSON(competency.Description), modeltext.JSON(competency.Taxonomy))
		}
		current = "\nHere are the current competencies in the course:\n" + strings.Join(lines, "\n\n") +
			"\nDo not repeat these competencies.\n"
	}
	prompt := prompts.Render("competency_extraction", prompts.Data{
		"taxonomy_list": strings.Join(taxonomies, ", "), "course_description": request.CourseDescription,
		"max_n": maxCount, "current_competencies": current,
	})
	result, err := run.Chat(ctx, llm.ChatRequest{
		Role: run.Role("competency_extraction_pipeline", "chat"), PipelineID: competencyBilling,
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return run.Failed(ctx, "Fatal error.", err)
	}
	return run.WithUsage(callback.Fields{"result": parseCompetencies(result.Text, maxCount)}), nil
}

// parseCompetencies returns up to maxCount competencies from text. Objects
// without a title, a description or a known level are left out.
func parseCompetencies(text string, maxCount int) []api.Competency {
	competencies := []api.Competency{}
	for len(competencies) < maxCount {
		start := strings.IndexByte(text, '{')
		if start < 0 {
			break
		}
		text = text[start:]
		object, rest := modeltext.CutObject(text)
		var competency struct {
			Title       *string
			Description *string
			Taxonomy    api.CompetencyTaxonomy
		}
		if json.Unmarshal(object, &competency) != nil {
			text = text[1:]
			continue
		}
		text = rest
		// The prompt asks for short titles and the chosen taxonomies. A result
		// that misses this is still useful, because an instructor reviews it.
		if competency.Title != nil && competency.Description != nil && competency.Taxonomy.Valid() {
			competencies = append(competencies, api.Competency{
				Title: *competency.Title, Description: *competency.Description, Taxonomy: competency.Taxonomy,
			})
		}
	}
	return competencies
}

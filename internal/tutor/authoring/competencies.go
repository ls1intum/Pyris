package authoring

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

const competencyBilling = "IRIS_COMPETENCY_GENERATION"

func (s *Service) ExtractCompetencies(ctx context.Context, dto api.CompetencyExtractionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := agent.Run{Clients: (*agent.Clients)(s), Reporter: cb, Settings: dto.Execution.Settings}
	maxN := 10
	if dto.MaxN != nil {
		maxN = *dto.MaxN
	}
	options := api.Value(dto.TaxonomyOptions)
	if dto.CourseDescription == "" || len(options) == 0 || maxN <= 0 {
		return r.Failed(ctx, "Fatal error.", errors.New("course description, taxonomy options and a positive maxN are required"))
	}
	taxonomies := make([]string, len(options))
	for i, taxonomy := range options {
		taxonomies[i] = string(taxonomy)
	}
	var current string
	if competencies := api.Value(dto.CurrentCompetencies); len(competencies) > 0 {
		lines := make([]string, len(competencies))
		for i, competency := range competencies {
			lines[i] = fmt.Sprintf("{\n    \"title\": %s,\n    \"description\": %s,\n    \"taxonomy\": %s\n}",
				modeltext.JSON(competency.Title), modeltext.JSON(competency.Description), modeltext.JSON(competency.Taxonomy))
		}
		current = "\nHere are the current competencies in the course:\n" + strings.Join(lines, "\n\n") +
			"\nDo not repeat these competencies.\n"
	}
	prompt := prompts.Render("competency_extraction", prompts.Data{
		"taxonomy_list": strings.Join(taxonomies, ", "), "course_description": dto.CourseDescription,
		"max_n": maxN, "current_competencies": current,
	})
	result, err := r.Chat(ctx, llm.ChatRequest{
		Role: r.Role("competency_extraction_pipeline", "chat"), PipelineID: competencyBilling,
		Messages: []llm.Message{llm.TextMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return r.Failed(ctx, "Fatal error.", err)
	}
	return r.Complete(callback.Fields{"result": parseCompetencies(result.Text, maxN)}), nil
}

func parseCompetencies(text string, maxN int) []api.Competency {
	results := []api.Competency{}
	for len(results) < maxN {
		start := strings.IndexByte(text, '{')
		if start < 0 {
			break
		}
		text = text[start:]
		object, rest := modeltext.LooseObject(text)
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
			results = append(results, api.Competency{
				Title: *competency.Title, Description: *competency.Description, Taxonomy: competency.Taxonomy,
			})
		}
	}
	return results
}

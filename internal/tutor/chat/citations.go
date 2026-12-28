package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/pythontext"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
	"github.com/ls1intum/Pyris/internal/tutor/quiz"
)

func cleanDraft(text string) string {
	draft := strings.ReplaceAll(citation.CleanDraft(text), quiz.Placeholder, "")
	for size := min(len(quiz.Placeholder)-1, len(draft)); size > 0; size-- {
		if strings.HasSuffix(draft, quiz.Placeholder[:size]) {
			draft = draft[:len(draft)-size]
			break
		}
	}
	return strings.TrimRight(draft, " \t")
}

func cleanCitationLabel(text string) string {
	return strings.Join(strings.Fields(strings.NewReplacer(":", " -", "]", ")", "[", "(").Replace(text)), " ")
}

func (c *chatRun) addCitations(ctx context.Context, answer, language string) string {
	registry := c.material.Citations
	ids := citation.CitedIDs(answer, registry)
	labels := map[int]citation.Label{}
	if len(ids) != 0 && ctx.Err() == nil {
		excerpts := make([]string, 0, len(ids))
		for _, id := range ids {
			if source, ok := registry.Citable(id); ok {
				excerpts = append(excerpts, fmt.Sprintf("Source %d:\n%s", id, pythontext.Prefix(strings.TrimSpace(source.Content), 1500)))
			}
		}
		prompt := prompts.Render("citation_label_prompt", prompts.Data{"language": language, "sources": strings.Join(excerpts, "\n\n")})
		modelRequest := llm.ChatRequest{
			Role: c.VariantRole("citation_pipeline", "default", "keyword_summary"), PipelineID: "IRIS_CITATION_PIPELINE",
			Messages: []llm.Message{llm.TextMessage("user", prompt)}, Temperature: api.Ptr(0.0),
			ResponseFormat: modeltext.ResponseFormat("CitationLabels", "The labels of all cited sources, in one schema-enforced answer.", modeltext.ObjectSchema(modeltext.Property{Name: "labels", Schema: modeltext.ArraySchema(modeltext.ObjectSchema(
				modeltext.Property{Name: "source", Schema: map[string]any{"type": "integer"}}, modeltext.Property{Name: "keyword", Schema: modeltext.StringSchema()}, modeltext.Property{Name: "summary", Schema: modeltext.StringSchema()},
			))})),
		}
		result, err := c.Chat(ctx, modelRequest)
		var response struct {
			Labels []struct {
				Source  int    `json:"source"`
				Keyword string `json:"keyword"`
				Summary string `json:"summary"`
			} `json:"labels"`
		}
		if err == nil && json.Unmarshal([]byte(modeltext.UnwrapJSON(result.Text)), &response) == nil {
			for _, label := range response.Labels {
				labels[label.Source] = citation.Label{
					Keyword: cleanCitationLabel(label.Keyword), Summary: cleanCitationLabel(label.Summary),
				}
			}
		}
	}
	return citation.Render(answer, registry, labels)
}

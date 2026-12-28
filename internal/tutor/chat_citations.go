package tutor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

func chatDraft(text string) string {
	draft := strings.ReplaceAll(search.CitationFreeDraft(text), quizPlaceholder, "")
	for size := min(len(quizPlaceholder)-1, len(draft)); size > 0; size-- {
		if strings.HasSuffix(draft, quizPlaceholder[:size]) {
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
	registry := c.material.citations
	ids := search.CitedSourceIDs(answer, registry)
	labels := map[int]search.CitationLabel{}
	if len(ids) != 0 && ctx.Err() == nil {
		excerpts := make([]string, 0, len(ids))
		for _, id := range ids {
			if source, ok := registry.Citable(id); ok {
				excerpts = append(excerpts, fmt.Sprintf("Source %d:\n%s", id, clipRunes(strings.TrimSpace(source.Content), 1500)))
			}
		}
		prompt := renderPrompt("citation_label_prompt", promptData{"language": language, "sources": strings.Join(excerpts, "\n\n")})
		req := llm.ChatRequest{
			Role: c.sideRole("citation_pipeline", "default", "keyword_summary"), PipelineID: "IRIS_CITATION_PIPELINE",
			Messages: []llm.Message{textMessage("user", prompt)}, Temperature: api.Ptr(0.0),
			ResponseFormat: schemaResponse("CitationLabels", "The labels of all cited sources, in one schema-enforced answer.", jsonObject(property{"labels", jsonArray(jsonObject(
				property{"source", map[string]any{"type": "integer"}}, property{"keyword", plainString()}, property{"summary", plainString()},
			))})),
		}
		result, err := c.chat(ctx, req)
		var rendered struct {
			Labels []struct {
				Source  int    `json:"source"`
				Keyword string `json:"keyword"`
				Summary string `json:"summary"`
			} `json:"labels"`
		}
		if err == nil && json.Unmarshal([]byte(unwrapJSON(result.Text)), &rendered) == nil {
			for _, label := range rendered.Labels {
				labels[label.Source] = search.CitationLabel{
					Keyword: cleanCitationLabel(label.Keyword), Summary: cleanCitationLabel(label.Summary),
				}
			}
		}
	}
	return search.RenderCitations(answer, registry, labels)
}

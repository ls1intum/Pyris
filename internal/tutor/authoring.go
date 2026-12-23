package tutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search"
)

const (
	rewritingBilling     = "IRIS_REWRITING_PIPELINE"
	competencyBilling    = "IRIS_COMPETENCY_GENERATION"
	inconsistencyBilling = "IRIS_INCONSISTENCY_CHECK"
)

func (s *Service) Rewrite(ctx context.Context, dto api.RewritingPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, settings: dto.Execution.Settings, reporter: cb}
	if dto.ToBeRewritten == "" {
		return r.failed(ctx, "Fatal error.", errors.New("you need to provide a text to rewrite"))
	}

	variant := r.variant()
	prompt := renderPrompt("rewriting_"+variant, promptData{"rewritten_text": dto.ToBeRewritten})
	rewritten, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("rewriting_pipeline", "rewriting"), PipelineID: rewritingBilling,
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return r.failed(ctx, "Fatal error.", err)
	}
	answer := unwrapFence(rewritten.Text, "markdown")
	fields := callback.Fields{
		"result": answer, "inconsistencies": []string{}, "improvement": "", "suggestions": []string{},
	}

	if variant == "faq" {
		faqs, err := s.retrieval.RetrieveFAQs(ctx, r.scope(dto.CourseId), answer, 10, 0.75, r.local())
		if err != nil {
			return r.failed(ctx, "Fatal error.", err)
		}
		if len(faqs) != 0 {
			check, err := r.checkFAQConsistency(ctx, faqs, answer)
			if err != nil {
				return r.failed(ctx, "Fatal error.", err)
			}
			if strings.Contains(strings.ToLower(check.Type), "inconsistent") {
				inconsistent := make([]string, len(check.FAQs))
				for i, faq := range check.FAQs {
					var id string
					if err := json.Unmarshal(faq.ID, &id); err != nil {
						id = string(faq.ID)
					}
					inconsistent[i] = fmt.Sprintf("FAQ ID: %s, Title: %s, Answer: %s", id, faq.Title, faq.Answer)
				}
				fields["inconsistencies"] = inconsistent
				fields["improvement"] = check.Improved
				if check.Suggestions != nil {
					fields["suggestions"] = check.Suggestions
				}
			}
		}
	}
	return r.complete(fields), nil
}

type faqConsistency struct {
	Type string `json:"type"`
	FAQs []struct {
		ID     json.RawMessage `json:"faq_id"`
		Title  string          `json:"faq_question_title"`
		Answer string          `json:"faq_question_answer"`
	} `json:"faqs"`
	Suggestions []string `json:"suggestion"`
	Improved    string   `json:"improved version"`
}

func (r *run) checkFAQConsistency(ctx context.Context, faqs []search.FAQ, answer string) (faqConsistency, error) {
	promptFAQs := make([]map[string]any, len(faqs))
	for i, faq := range faqs {
		promptFAQs[i] = map[string]any{
			"course_id": faq.CourseID, "faq_id": faq.FAQID, "question_title": faq.QuestionTitle,
			"question_answer": faq.QuestionAnswer, "base_url": faq.BaseURL,
		}
	}
	prompt := renderPrompt("rewriting_consistency", promptData{"faqs": jsonText(promptFAQs), "final_result": answer})
	result, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("rewriting_pipeline", "consistency"), PipelineID: rewritingBilling,
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.0),
	})
	var check faqConsistency
	if err != nil {
		return check, err
	}
	if err := json.Unmarshal([]byte(unwrapFence(result.Text, "json")), &check); err != nil {
		return check, fmt.Errorf("decode FAQ consistency: %w", err)
	}
	return check, nil
}

func (s *Service) Competencies(ctx context.Context, dto api.CompetencyExtractionPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, reporter: cb, settings: dto.Execution.Settings}
	maxN := 10
	if dto.MaxN != nil {
		maxN = *dto.MaxN
	}
	options := api.Value(dto.TaxonomyOptions)
	if dto.CourseDescription == "" || len(options) == 0 || maxN <= 0 {
		return r.failed(ctx, "Fatal error.", errors.New("course description, taxonomy options and a positive maxN are required"))
	}
	taxonomies := make([]string, len(options))
	for i, taxonomy := range options {
		taxonomies[i] = string(taxonomy)
	}
	var current string
	if competencies := api.Value(dto.CurrentCompetencies); len(competencies) > 0 {
		lines := make([]string, len(competencies))
		for i, competency := range competencies {
			data, _ := json.MarshalIndent(competency, "", "    ")
			lines[i] = string(data)
		}
		current = "\nHere are the current competencies in the course:\n" + strings.Join(lines, "\n\n") +
			"\nDo not repeat these competencies.\n"
	}
	prompt := renderPrompt("competency_extraction", promptData{
		"taxonomy_list": strings.Join(taxonomies, ", "), "course_description": dto.CourseDescription,
		"max_n": maxN, "current_competencies": current,
	})
	result, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("competency_extraction_pipeline", "chat"), PipelineID: competencyBilling,
		Messages: []llm.Message{textMessage("system", prompt)}, Temperature: api.Ptr(0.4),
	})
	if err != nil {
		return r.failed(ctx, "Fatal error.", err)
	}
	return r.complete(callback.Fields{"result": parseCompetencies(result.Text, options, maxN)}), nil
}

func parseCompetencies(text string, options []api.CompetencyTaxonomy, maxN int) []api.Competency {
	results := []api.Competency{}
	for len(results) < maxN {
		start := strings.IndexByte(text, '{')
		if start < 0 {
			break
		}
		text = text[start:]
		decoder := json.NewDecoder(strings.NewReader(text))
		var competency struct {
			Title       *string
			Description *string
			Taxonomy    api.CompetencyTaxonomy
		}
		if err := decoder.Decode(&competency); err != nil {
			text = text[1:]
			continue
		}
		text = text[decoder.InputOffset():]
		if competency.Title != nil && competency.Description != nil &&
			len(strings.Fields(*competency.Title)) <= 4 && slices.Contains(options, competency.Taxonomy) {
			results = append(results, api.Competency{
				Title: *competency.Title, Description: *competency.Description, Taxonomy: competency.Taxonomy,
			})
		}
	}
	return results
}

func (s *Service) Inconsistency(ctx context.Context, dto api.InconsistencyCheckPipelineExecutionDTO, cb callback.Reporter) (callback.Fields, error) {
	r := run{svc: s, reporter: cb, settings: dto.Execution.Settings}
	cb.Update(nil)

	exercise := dto.Exercise
	templateFiles := api.Value(exercise.TemplateRepository)
	solutionFiles := api.Value(exercise.SolutionRepository)
	fileSet := make(map[string]struct{}, len(templateFiles)+len(solutionFiles))
	for path := range templateFiles {
		fileSet[path] = struct{}{}
	}
	for path := range solutionFiles {
		fileSet[path] = struct{}{}
	}
	paths := slices.Sorted(maps.Keys(fileSet))

	type solverResult struct {
		result llm.ChatResult
		err    error
	}
	responses := make([]solverResult, len(paths))
	jobs := make(chan int)
	solverRole := r.role("inconsistency_check_pipeline", "solver")
	var workers guard.WaitGroup
	// Use the same bounded fanout as LangChain's Python thread pool.
	for range min(len(paths), runtime.GOMAXPROCS(0)+4, 32) {
		workers.Go(ctx, func() {
			for i := range jobs {
				path := paths[i]
				prompt := renderPrompt("inconsistency_solver", promptData{
					"file_path": path, "problem_statement": api.Value(exercise.ProblemStatement),
					"template_file": exerciseFile(templateFiles, path), "solution_file": exerciseFile(solutionFiles, path),
				})
				result, err := guard.Call(ctx, func() (llm.ChatResult, error) {
					return s.models.Chat(ctx, llm.ChatRequest{
						Role: solverRole, PipelineID: inconsistencyBilling,
						Messages: []llm.Message{textMessage("user", prompt)},
					})
				})
				responses[i] = solverResult{result: result, err: err}
			}
		})
	}
dispatch:
	for i := range paths {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	workers.Wait()

	var issues []string
	var solverErr error
	for i, response := range responses {
		r.usage = append(r.usage, response.result.Usage...)
		if solverErr == nil {
			solverErr = response.err
		}
		issues = append(issues, fmt.Sprintf("<PotentialFileIssues filePath=`%s`>\n%s\n</PotentialFileIssues>",
			paths[i], response.result.Text))
	}
	if solverErr != nil || ctx.Err() != nil {
		return r.failed(ctx, "Fatal error.", solverErr)
	}
	prompt := renderPrompt("inconsistency_prettify", promptData{
		"problem_statement": api.Value(exercise.ProblemStatement), "consistency_issues": strings.Join(issues, "\n"),
	})
	summary, err := r.chat(ctx, llm.ChatRequest{
		Role: r.role("inconsistency_check_pipeline", "prettify"), PipelineID: inconsistencyBilling,
		Messages: []llm.Message{textMessage("user", prompt)},
	})
	if err != nil {
		return r.failed(ctx, "Fatal error.", err)
	}
	result := unwrapFence(summary.Text, "markdown")
	result = topHeading.ReplaceAllString(result, "")
	result = summaryHeading.ReplaceAllString(result, "")
	return r.complete(callback.Fields{"result": result}), nil
}

var (
	topHeading     = regexp.MustCompile("^#\\s.*?\\n")
	summaryHeading = regexp.MustCompile("^#+.*?Summary of Consistency Issues\\s*\\n")
)

func exerciseFile(files map[string]string, path string) string {
	if file, ok := files[path]; ok {
		return file
	}
	return "no file found"
}

func unwrapFence(text, language string) string {
	text = strings.TrimSpace(text)
	const fence = "```"
	if len(text) >= 2*len(fence) && strings.HasPrefix(text, fence) && strings.HasSuffix(text, fence) {
		text = strings.TrimSuffix(strings.TrimPrefix(text, fence), fence)
		text = strings.TrimPrefix(text, language)
	}
	return strings.TrimSpace(text)
}

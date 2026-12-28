package tutor

import (
	"context"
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
)

const inconsistencyBilling = "IRIS_INCONSISTENCY_CHECK"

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
	result := unwrapMarkdown(summary.Text)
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

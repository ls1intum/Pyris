package authoring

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
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/modeltext"
	"github.com/ls1intum/Pyris/internal/tutor/prompts"
)

const inconsistencyBilling = "IRIS_INCONSISTENCY_CHECK"

func (s *Service) FindInconsistencies(ctx context.Context, request api.InconsistencyCheckPipelineExecutionDTO, reporter callback.Reporter) (callback.Fields, error) {
	run := agent.Run{Clients: (*agent.Clients)(s), Reporter: reporter, Settings: request.Execution.Settings}
	reporter.Update(nil)

	exercise := request.Exercise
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
	solverRole := run.Role("inconsistency_check_pipeline", "solver")
	var workers guard.WaitGroup
	// Use the same bounded fanout as LangChain's Python thread pool.
	for range min(len(paths), runtime.GOMAXPROCS(0)+4, 32) {
		workers.Go(ctx, func() {
			for i := range jobs {
				path := paths[i]
				prompt := prompts.Render("inconsistency_solver", prompts.Data{
					"file_path": path, "problem_statement": api.Value(exercise.ProblemStatement),
					"template_file": fileOrNotice(templateFiles, path), "solution_file": fileOrNotice(solutionFiles, path),
				})
				result, err := guard.Call(ctx, func() (llm.ChatResult, error) {
					return s.Models.Chat(ctx, llm.ChatRequest{
						Role: solverRole, PipelineID: inconsistencyBilling,
						Messages: []llm.Message{llm.TextMessage("user", prompt)},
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
		run.Usage = append(run.Usage, response.result.Usage...)
		if solverErr == nil {
			solverErr = response.err
		}
		issues = append(issues, fmt.Sprintf("<PotentialFileIssues filePath=`%s`>\n%s\n</PotentialFileIssues>",
			paths[i], response.result.Text))
	}
	if solverErr != nil || ctx.Err() != nil {
		return run.Failed(ctx, "Fatal error.", solverErr)
	}
	prompt := prompts.Render("inconsistency_prettify", prompts.Data{
		"problem_statement": api.Value(exercise.ProblemStatement), "consistency_issues": strings.Join(issues, "\n"),
	})
	summary, err := run.Chat(ctx, llm.ChatRequest{
		Role: run.Role("inconsistency_check_pipeline", "prettify"), PipelineID: inconsistencyBilling,
		Messages: []llm.Message{llm.TextMessage("user", prompt)},
	})
	if err != nil {
		return run.Failed(ctx, "Fatal error.", err)
	}
	result := modeltext.UnwrapMarkdown(summary.Text)
	result = topHeadingPattern.ReplaceAllString(result, "")
	result = summaryHeadingPattern.ReplaceAllString(result, "")
	return run.WithUsage(callback.Fields{"result": result}), nil
}

var (
	topHeadingPattern     = regexp.MustCompile("^#\\s.*?\\n")
	summaryHeadingPattern = regexp.MustCompile("^#+.*?Summary of Consistency Issues\\s*\\n")
)

func fileOrNotice(files map[string]string, path string) string {
	if file, ok := files[path]; ok {
		return file
	}
	return "no file found"
}

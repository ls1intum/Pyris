package chat

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
	"github.com/ls1intum/Pyris/internal/tutor/agent"
	"github.com/ls1intum/Pyris/internal/tutor/conversation"
	"github.com/ls1intum/Pyris/internal/tutor/materialtools"
	"github.com/ls1intum/Pyris/internal/tutor/quiz"
	"github.com/ls1intum/Pyris/internal/tutor/replylanguage"
)

type chatRun struct {
	agent.Run
	request       api.ChatPipelineExecutionDTO
	material      materialtools.SearchTools
	view          materialtools.LectureView
	switchTo      *suggestedContext
	quizQuestions []conversation.QuizQuestion
	isQuizSet     bool
	activity      agent.ActivityTracker
}

type Service agent.Clients

func (s *Service) Answer(ctx context.Context, request api.ChatPipelineExecutionDTO, event string, reporter callback.Reporter) (callback.Fields, error) {
	run := chatRun{
		Run:     agent.Run{Clients: (*agent.Clients)(s), Reporter: reporter, Settings: request.Settings},
		request: request, view: materialtools.ParseLectureView(api.Value(request.Context)), activity: agent.ActivityTracker{Reporter: reporter},
	}
	reporter.Update(nil)
	modelRequest := llm.ChatRequest{
		Role: run.Role("chat_pipeline", "chat"), PipelineID: chatBilling(request.ChatMode), Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the chat pipeline."
	model, err := s.Models.Resolve(modelRequest.Role)
	if err != nil {
		return run.Failed(ctx, failureMessage, err)
	}

	visible := conversation.WithoutSummaries(api.Value(request.ChatHistory))
	history := conversation.Recent(visible)
	var summary string
	var budget *agent.OutputBudget
	if model.MaxInputTokens > 0 {
		summary, history = conversation.AfterLatestSummary(api.Value(request.ChatHistory))
		history = conversation.LatestWithin(history, model.MaxInputTokens)
		budget = &agent.OutputBudget{MaxResult: model.MaxInputTokens / 10, Remaining: model.MaxInputTokens / 4}
	}
	history = conversation.WithContent(history)

	run.material = materialtools.SearchTools{Run: &run.Run, Scope: run.lectureScope, Citations: citation.NewRegistry(true)}
	positions := run.prepareMaterial(ctx)
	systemPrompt := run.systemPrompt()
	modelRequest.Messages = conversation.ModelMessages(systemPrompt, summary, history, run.turnPrompt(event, positions), true)
	tools := run.chatTools(visible)
	if request.ChatMode != api.PROGRAMMINGEXERCISECHAT && api.Value(request.Settings.StreamResponse) {
		modelRequest.OnDelta = func(delta string) {
			// The guide checks answers about a programming exercise first.
			if run.activeMode() != api.PROGRAMMINGEXERCISECHAT {
				reporter.AppendDraft(delta, cleanDraft)
			}
		}
		modelRequest.OnReset = reporter.ResetDraft
	}

	narrated := map[string]bool{}
	narrate := func(text string) {
		text = strings.TrimSpace(citation.StripSourceMarkers(text))
		if text == "" || narrated[text] {
			return
		}
		narrated[text] = true
		reporter.Update(callback.Fields{"result": text, "final": false, "messageActivities": run.activity.NextToolActivities()})
	}
	answer, err := run.RunTools(ctx, agent.Options{
		Request: modelRequest, Model: model, Tools: tools, Activity: &run.activity, Budget: budget,
		Narrate: narrate, ObserveToolOutput: run.material.Citations.MarkDelivered,
	})
	if err != nil {
		fields, failure := run.Failed(ctx, failureMessage, err)
		if len(run.activity.Activities) != 0 {
			run.activity.Sequence++
			fields["activitySeq"] = run.activity.Sequence
			fields["activities"] = run.activity.ToolActivities()
		}
		return fields, failure
	}

	// Compaction and the answer's post-processing do not depend on one
	// another. Take a separate copy of the usage result from the background call.
	compaction := run.startCompaction(ctx, model, answer, history, systemPrompt, summary, tools)
	result := answer.Final.Text
	if run.activeMode() == api.PROGRAMMINGEXERCISECHAT {
		result = run.reviewDraft(ctx, result)
	}
	answerLanguage := replylanguage.Of(result, conversation.LatestUserText(history), conversation.LanguageTurns(visible), api.Value(request.User.LangKey))
	result = run.addCitations(ctx, result, answerLanguage)
	answerWithoutQuiz := result
	result = quiz.Insert(result, run.quizQuestions, run.isQuizSet)

	run.activity.Sequence++
	fields := callback.Fields{
		"result": result, "final": true, "activities": run.activity.ToolActivities(),
		"activitySeq": run.activity.Sequence, "messageActivities": run.activity.NextToolActivities(),
	}
	if run.switchTo != nil {
		fields["suggestedContext"] = run.switchTo
	}
	reporter.Update(run.WithUsage(fields))

	finalFields := callback.Fields{}
	title := run.newSessionTitle(ctx, api.Value(request.SessionTitle), history, answerWithoutQuiz, answerLanguage)
	if title != "" {
		finalFields["sessionTitle"] = title
	}
	var suggestionVariant string
	switch request.ChatMode {
	case api.COURSECHAT:
		suggestionVariant = "course"
	case api.PROGRAMMINGEXERCISECHAT:
		suggestionVariant = "exercise"
	}
	if suggestionVariant != "" && result != "" && ctx.Err() == nil {
		suggestions := run.followUpQuestions(ctx, suggestionVariant, visible, result, answerLanguage)
		suggestionFields := callback.Fields{"suggestions": suggestions}
		if title != "" {
			suggestionFields["sessionTitle"] = title
		}
		if reporter.Update(suggestionFields) {
			delete(finalFields, "sessionTitle")
		} else {
			finalFields["suggestions"] = suggestions
		}
	}
	if compaction != nil {
		compacted := <-compaction
		run.Usage = append(run.Usage, compacted.usage...)
		if compacted.summary != nil {
			finalFields["compaction"] = compacted.summary
		}
	}
	return run.WithUsage(finalFields), ctx.Err()
}

func chatBilling(mode api.IrisChatMode) string {
	switch mode {
	case api.COURSECHAT:
		return "IRIS_CHAT_COURSE_MESSAGE"
	case api.LECTURECHAT:
		return "IRIS_CHAT_LECTURE_MESSAGE"
	case api.PROGRAMMINGEXERCISECHAT, api.TEXTEXERCISECHAT:
		return "IRIS_CHAT_EXERCISE_MESSAGE"
	default:
		return "NOT_SET"
	}
}

func (c *chatRun) prepareMaterial(ctx context.Context) []string {
	scope := c.CourseScope(c.request.Course.Id)
	var content material.LectureContent
	var queries guard.WaitGroup
	if len(c.view.Slides)+len(c.view.Videos) != 0 {
		queries.Go(ctx, func() {
			content, _ = c.Clients.Retrieval.ContentAt(ctx, scope, c.view.Slides, c.view.Videos)
		})
	}
	queries.Go(ctx, func() {
		c.material.HasLectures = c.Clients.Retrieval.HasLectures(ctx, scope)
		if c.material.HasLectures {
			stored, _ := c.Clients.Retrieval.CourseMaterialLanguage(ctx, scope)
			c.material.Language = replylanguage.Name(stored)
		}
	})
	queries.Go(ctx, func() { c.material.HasFAQs = c.Clients.Retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return c.view.DescribePositions(content, c.material.Citations)
}

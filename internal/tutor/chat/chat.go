package chat

// This file contains the steps of an answer.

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

// chatRun is the state of one answer. It is used by one goroutine, except for
// the preparation and the summary.
type chatRun struct {
	agent.Run
	// request is the message with everything that Artemis knows about the
	// course and the student.
	request api.ChatPipelineExecutionDTO
	// material contains the searches and their results.
	material materialtools.SearchTools
	// view is what the student is looking at.
	view materialtools.LectureView
	// switchTo is the exercise, the lecture or the course to which the model
	// has switched, or nil.
	switchTo *suggestedContext
	// quizQuestions are the questions that were generated so far.
	quizQuestions []conversation.QuizQuestion
	// isQuizSet is true if the quiz has to be shown as a set, see
	// [quiz.Insert].
	isQuizSet bool
	// activity contains the calls of the tools for the student.
	activity agent.ActivityTracker
}

// Service contains the pipeline. It is [agent.Clients] under another name, so
// that a method can be added to it.
type Service agent.Clients

// Answer writes the answer to the last message in request. It sends the answer
// with reporter and returns the fields of the last callback, which follows
// after it.
//
// event is empty for an ordinary message. Otherwise Artemis has started the
// chat because something has happened, for example a failed build, and the
// prompt tells the model so.
//
// An error means that there is no answer. What fails after the answer was sent,
// for example the title, is left out.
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

	// A model with a known context size reads as much of the conversation as
	// fits, beginning with the last summary. Other models read the last
	// messages.
	visible := conversation.WithoutSummaries(api.Value(request.ChatHistory))
	history := conversation.Recent(visible)
	var summary string
	var budget *agent.OutputBudget
	if model.MaxInputTokens > 0 {
		summary, history = conversation.AfterLatestSummary(api.Value(request.ChatHistory))
		history = conversation.LatestWithin(history, model.MaxInputTokens)
		// One result gets a tenth of the context, all results together a
		// quarter. The budget counts bytes, so in tokens it is even smaller.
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
	// A model often says what it is going to do before it calls a tool. This is
	// sent as a message of its own.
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

	// The summary is written while the answer is finished. It returns its usage
	// separately, because the run is used by this goroutine.
	compaction := run.startCompaction(ctx, model, answer, history, systemPrompt, summary, tools)
	result := answer.Final.Text
	if run.activeMode() == api.PROGRAMMINGEXERCISECHAT {
		result = run.reviewDraft(ctx, result)
	}
	answerLanguage := replylanguage.Of(result, conversation.LatestUserText(history), conversation.LanguageTurns(visible), api.Value(request.User.LangKey))
	result = run.addCitations(ctx, result, answerLanguage)
	// The title is made from the answer without the JSON of the quiz.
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
		// What Artemis has not received is sent again with the last callback.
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

// chatBilling returns the name under which Artemis books the cost of an answer.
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

// prepareMaterial asks the database at the same time what the student sees,
// whether the course has lectures and FAQs, and in which language they are. It
// returns the sentences about the position for the prompt. If something cannot
// be found out, the chat works without it.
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

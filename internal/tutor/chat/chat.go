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
	dto      api.ChatPipelineExecutionDTO
	material materialtools.SearchTools
	view     materialtools.LectureView
	switchTo *suggestedContext
	quiz     []conversation.QuizQuestion
	quizSet  bool
	activity agent.ActivityTracker
}

type Service agent.Clients

func (s *Service) Answer(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, cb callback.Reporter) (callback.Fields, error) {
	c := chatRun{
		Run: agent.Run{Clients: (*agent.Clients)(s), Reporter: cb, Settings: dto.Settings},
		dto: dto, view: materialtools.ParseLectureView(api.Value(dto.Context)), activity: agent.ActivityTracker{Reporter: cb},
	}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: c.Role("chat_pipeline", "chat"), PipelineID: chatBilling(dto.ChatMode), Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the chat pipeline."
	model, err := s.Models.Resolve(req.Role)
	if err != nil {
		return c.Failed(ctx, failureMessage, err)
	}

	visible := conversation.WithoutSummaries(api.Value(dto.ChatHistory))
	history := conversation.Recent(visible)
	var summary string
	var budget *agent.OutputBudget
	if model.MaxInputTokens > 0 {
		summary, history = conversation.AfterLatestSummary(api.Value(dto.ChatHistory))
		history = conversation.FitInto(history, model.MaxInputTokens)
		budget = &agent.OutputBudget{MaxResult: model.MaxInputTokens / 10, Remaining: model.MaxInputTokens / 4}
	}
	history = conversation.WithContent(history)

	c.material = materialtools.SearchTools{Run: &c.Run, Scope: c.lectureScope, Citations: citation.NewRegistry(true)}
	positions := c.prepareMaterial(ctx)
	system := c.systemPrompt()
	req.Messages = conversation.ModelMessages(system, summary, history, c.turnPrompt(event, positions), true)
	tools := c.chatTools(visible)
	if dto.ChatMode != api.PROGRAMMINGEXERCISECHAT && api.Value(dto.Settings.StreamResponse) {
		req.OnDelta = func(delta string) {
			// The guide checks answers about a programming exercise first.
			if c.effectiveMode() != api.PROGRAMMINGEXERCISECHAT {
				cb.Delta(delta, chatDraft)
			}
		}
		req.OnReset = cb.ResetDelta
	}

	narrated := map[string]bool{}
	narrate := func(text string) {
		text = strings.TrimSpace(citation.StripSourceMarkers(text))
		if text == "" || narrated[text] {
			return
		}
		narrated[text] = true
		cb.Update(callback.Fields{"result": text, "final": false, "messageActivities": c.activity.NextToolActivities()})
	}
	answer, err := c.RunTools(ctx, agent.Options{
		Request: req, Model: model, Tools: tools, Activity: &c.activity, Budget: budget,
		Narrate: narrate, ObserveToolOutput: c.material.Citations.MarkDelivered,
	})
	if err != nil {
		fields, failure := c.Failed(ctx, failureMessage, err)
		if len(c.activity.Activities) != 0 {
			c.activity.Sequence++
			fields["activitySeq"] = c.activity.Sequence
			fields["activities"] = c.activity.ToolActivities()
		}
		return fields, failure
	}

	// Compaction and the answer's post-processing do not depend on one
	// another. Take a separate copy of the usage result from the background call.
	compaction := c.startCompaction(ctx, model, answer, history, system, summary, tools)
	result := answer.Final.Text
	if c.effectiveMode() == api.PROGRAMMINGEXERCISECHAT {
		result = c.guide(ctx, result)
	}
	answerLanguage := replylanguage.Of(result, conversation.LatestUserText(history), conversation.LanguageTurns(visible), api.Value(dto.User.LangKey))
	result = c.addCitations(ctx, result, answerLanguage)
	forTitle := result
	result = quiz.Insert(result, c.quiz, c.quizSet)

	c.activity.Sequence++
	fields := callback.Fields{
		"result": result, "final": true, "activities": c.activity.ToolActivities(),
		"activitySeq": c.activity.Sequence, "messageActivities": c.activity.NextToolActivities(),
	}
	if c.switchTo != nil {
		fields["suggestedContext"] = c.switchTo
	}
	cb.Update(c.Complete(fields))

	finish := callback.Fields{}
	title := c.sessionTitle(ctx, api.Value(dto.SessionTitle), history, forTitle, answerLanguage)
	if title != "" {
		finish["sessionTitle"] = title
	}
	var suggestionVariant string
	switch dto.ChatMode {
	case api.COURSECHAT:
		suggestionVariant = "course"
	case api.PROGRAMMINGEXERCISECHAT:
		suggestionVariant = "exercise"
	}
	if suggestionVariant != "" && result != "" && ctx.Err() == nil {
		suggestions := c.suggestions(ctx, suggestionVariant, visible, result, answerLanguage)
		suggestionFields := callback.Fields{"suggestions": suggestions}
		if title != "" {
			suggestionFields["sessionTitle"] = title
		}
		if cb.Update(suggestionFields) {
			delete(finish, "sessionTitle")
		} else {
			finish["suggestions"] = suggestions
		}
	}
	if compaction != nil {
		compacted := <-compaction
		c.Usage = append(c.Usage, compacted.tokens...)
		if compacted.summary != nil {
			finish["compaction"] = compacted.summary
		}
	}
	return c.Complete(finish), ctx.Err()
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
	scope := c.CourseScope(c.dto.Course.Id)
	var content material.LectureContent
	var queries guard.WaitGroup
	if len(c.view.Slides)+len(c.view.Videos) != 0 {
		queries.Go(ctx, func() {
			content, _ = c.Clients.Retrieval.ContextContent(ctx, scope, c.view.Slides, c.view.Videos)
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
	return c.view.Describe(content, c.material.Citations)
}

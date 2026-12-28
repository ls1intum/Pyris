package tutor

import (
	"context"
	"strings"

	"github.com/ls1intum/Pyris/internal/api"
	"github.com/ls1intum/Pyris/internal/callback"
	"github.com/ls1intum/Pyris/internal/guard"
	"github.com/ls1intum/Pyris/internal/llm"
	"github.com/ls1intum/Pyris/internal/search/citation"
	"github.com/ls1intum/Pyris/internal/search/material"
)

type chatRun struct {
	run
	dto      api.ChatPipelineExecutionDTO
	material materialTools
	view     lectureView
	switchTo *suggestedContext
	quiz     []quizQuestion
	quizSet  bool
	activity activityTracker
}

func (s *Service) Chat(ctx context.Context, dto api.ChatPipelineExecutionDTO, event string, cb callback.Reporter) (callback.Fields, error) {
	c := chatRun{
		run: run{svc: s, reporter: cb, settings: dto.Settings},
		dto: dto, view: parseLectureView(api.Value(dto.Context)), activity: activityTracker{reporter: cb},
	}
	cb.Update(nil)
	req := llm.ChatRequest{
		Role: c.role("chat_pipeline", "chat"), PipelineID: chatBilling(dto.ChatMode), Temperature: api.Ptr(0.5),
	}
	const failureMessage = "An error occurred while running the chat pipeline."
	model, err := s.models.Resolve(req.Role)
	if err != nil {
		return c.failed(ctx, failureMessage, err)
	}

	visible := historyWithoutSummaries(api.Value(dto.ChatHistory))
	history := recentHistory(visible)
	var summary string
	var budget *toolOutputBudget
	if model.MaxInputTokens > 0 {
		summary, history = splitHistory(api.Value(dto.ChatHistory))
		history = fitHistory(history, model.MaxInputTokens)
		budget = &toolOutputBudget{maxResult: model.MaxInputTokens / 10, remaining: model.MaxInputTokens / 4}
	}
	history = filterHistory(history)

	c.material = materialTools{run: &c.run, scope: c.lectureScope, citations: citation.NewRegistry(true)}
	positions := c.prepareMaterial(ctx)
	system := c.systemPrompt()
	req.Messages = promptHistory(system, summary, history, c.turnPrompt(event, positions), true)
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
		cb.Update(callback.Fields{"result": text, "final": false, "messageActivities": c.activity.nextMessageActivities()})
	}
	answer, err := c.agent(ctx, agentOptions{
		request: req, model: model, tools: tools, activity: &c.activity, budget: budget,
		narrate: narrate, observeText: c.material.citations.MarkDelivered,
	})
	if err != nil {
		fields, failure := c.failed(ctx, failureMessage, err)
		if len(c.activity.items) != 0 {
			c.activity.seq++
			fields["activitySeq"] = c.activity.seq
			fields["activities"] = c.activity.dropCommandActivities()
		}
		return fields, failure
	}

	// Compaction and the answer's post-processing do not depend on one
	// another. Take a separate copy of the usage result from the background call.
	compaction := c.startCompaction(ctx, model, answer, history, system, summary, tools)
	result := answer.final.Text
	if c.effectiveMode() == api.PROGRAMMINGEXERCISECHAT {
		result = c.guide(ctx, result)
	}
	answerLanguage := replyLanguage(result, latestUserText(history), languageTurns(visible), api.Value(dto.User.LangKey))
	result = c.addCitations(ctx, result, answerLanguage)
	forTitle := result
	result = insertQuiz(result, c.quiz, c.quizSet)

	c.activity.seq++
	fields := callback.Fields{
		"result": result, "final": true, "activities": c.activity.dropCommandActivities(),
		"activitySeq": c.activity.seq, "messageActivities": c.activity.nextMessageActivities(),
	}
	if c.switchTo != nil {
		fields["suggestedContext"] = c.switchTo
	}
	cb.Update(c.complete(fields))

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
		c.usage = append(c.usage, compacted.tokens...)
		if compacted.summary != nil {
			finish["compaction"] = compacted.summary
		}
	}
	return c.complete(finish), ctx.Err()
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
	scope := c.scope(c.dto.Course.Id)
	var content material.LectureContent
	var queries guard.WaitGroup
	if len(c.view.pages)+len(c.view.timestamps) != 0 {
		queries.Go(ctx, func() {
			content, _ = c.svc.retrieval.ContextContent(ctx, scope, c.view.pages, c.view.timestamps)
		})
	}
	queries.Go(ctx, func() {
		c.material.allowLecture = c.svc.retrieval.HasLectures(ctx, scope)
		if c.material.allowLecture {
			stored, _ := c.svc.retrieval.CourseMaterialLanguage(ctx, scope)
			c.material.language = courseLanguageName(stored)
		}
	})
	queries.Go(ctx, func() { c.material.allowFAQ = c.svc.retrieval.HasFAQs(ctx, scope) })
	queries.Wait()
	return c.view.buildPositions(content, c.material.citations)
}
